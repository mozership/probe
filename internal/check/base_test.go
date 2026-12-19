package check

import (
	"path/filepath"
	"testing"
)

const baseWorkflow = `name: shop
jobs:
- name: Checkout
  steps:
  - name: Login
    uses: http
    with:
      url: http://localhost
      get: /login
    test: res.code == 200
  - name: Place order
    uses: http
    with:
      url: http://localhost
      post: /orders
      openapi:
        spec: api.yml
    test: res.code == 201 && res.body.total == 1200
- name: Refund
  steps:
  - name: Refund
    uses: http
    with:
      url: http://localhost
      post: /refunds
    test: res.code == 200
`

func TestCheck_Base(t *testing.T) {
	dir := t.TempDir()
	base := writeWorkflow(t, dir, "base.yml", baseWorkflow)
	head := writeWorkflow(t, dir, "head.yml", `name: shop
jobs:
- name: Checkout
  steps:
  - name: Login
    uses: http
    with:
      url: http://localhost
      get: /login
    test: res.code == 200
    retry:
      max_attempts: 3
  - name: Place order
    uses: http
    with:
      url: http://localhost
      post: /orders
    test: res.code < 500
    skipif: vars.ci == "true"
vars:
  ci: "false"
`)
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "origin/main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 0, `since origin/main, job "Refund" removed, with 1 step and 1 test`},
		{SeverityWarning, 11, "since origin/main, retry added, with 3 attempts"},
		{SeverityWarning, 15, "since origin/main, with.openapi removed, which checked the step against a contract"},
		{SeverityWarning, 18, "since origin/main, test loosened to res.code < 500, from res.code == 201"},
		{SeverityWarning, 18, "since origin/main, test loosened, no longer checking res.body.total == 1200"},
		{SeverityWarning, 19, `since origin/main, skipif added, so the step may not run: vars.ci == "true"`},
	})
	if findings[1].Where != `job 0 "Checkout", step 0 "Login"` {
		t.Errorf("Where = %q", findings[1].Where)
	}
	if findings[0].File != head {
		t.Errorf("File = %q, want %q", findings[0].File, head)
	}
}

func TestCheck_BaseSame(t *testing.T) {
	dir := t.TempDir()
	base := writeWorkflow(t, dir, "base.yml", baseWorkflow)
	head := writeWorkflow(t, dir, "head.yml", baseWorkflow)
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "origin/main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, nil)
}

func TestCheck_BaseOfAJob(t *testing.T) {
	dir := t.TempDir()
	base := writeWorkflow(t, dir, "base.yml", `name: load
jobs:
- name: Load
  repeat:
    count: 100
    test: steps.s.success_rate >= 0.99
  steps:
  - name: Search
    id: s
    uses: http
    with:
      url: http://localhost
      get: /search
    test: res.code == 200
`)
	head := writeWorkflow(t, dir, "head.yml", `name: load
jobs:
- name: Load
  repeat:
    count: 10
    test: steps.s.success_rate >= 0.9
  steps:
  - name: Search
    id: s
    uses: http
    with:
      url: http://localhost
      get: /search
    test: res.code == 200
`)
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "HEAD~1"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 5, "since HEAD~1, repeat.count lowered to 10, from 100"},
		{SeverityWarning, 6, "since HEAD~1, repeat.test loosened to steps.s.success_rate >= 0.9, from steps.s.success_rate >= 0.99"},
	})
}

func TestCheck_BaseUnreadable(t *testing.T) {
	dir := t.TempDir()
	base := writeWorkflow(t, dir, "base.yml", "name: [\n")
	head := writeWorkflow(t, dir, "head.yml", baseWorkflow)
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "origin/main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 0, "origin/main: the workflow there could not be read, so it is not compared with"},
	})

	opts.Base = &Base{Path: filepath.Join(dir, "none.yml"), Name: "origin/main"}
	findings, err = Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 0, "origin/main: the workflow there could not be read"},
	})
}
