package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/actionref"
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
		{SeverityWarning, 15, "since origin/main, with.openapi no longer checks the step against a contract"},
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

func TestCheck_BaseJobsWithoutIDs(t *testing.T) {
	// Jobs without an id are matched by name, not by the id of their
	// place, so a job removed before another does not pair the two.
	dir := t.TempDir()
	job := func(name, test string) string {
		return "- name: " + name + "\n  steps:\n  - name: S\n    uses: http\n    with:\n      url: http://localhost\n      get: /\n    test: " + test + "\n"
	}
	base := writeWorkflow(t, dir, "base.yml", "name: w\njobs:\n"+job("A", "res.code == 200")+job("B", "res.code == 201"))
	head := writeWorkflow(t, dir, "head.yml", "name: w\njobs:\n"+job("B", "res.code == 201"))
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 0, `since main, job "A" removed, with 1 step and 1 test`},
	})
}

func TestCheck_BaseContractsOfItsOwnActions(t *testing.T) {
	// The earlier version's action.yml declares a contract that the
	// action's action.yml no longer does: the step that asked for it
	// checks less, though it still writes the key.
	action := func(dir, contracts string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "rpc"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rpc", "action.yml"), []byte("params: [addr, proto]\n"+contracts+"runs:\n  using: binary\n  path: rpc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const workflow = "name: a\njobs:\n- name: J\n  steps:\n  - name: Call\n    uses: ./rpc\n    with:\n      addr: localhost:50051\n      proto:\n        files: [api.proto]\n    test: res.ok\n"
	baseDir, headDir := t.TempDir(), t.TempDir()
	action(baseDir, "contracts: [proto]\n")
	action(headDir, "")
	base := writeWorkflow(t, baseDir, "w.yml", workflow)
	head := writeWorkflow(t, headDir, "w.yml", workflow)
	opts := CheckOptions{Actions: []string{"http"}, Manifest: actionref.ReadManifest, Base: &Base{Path: base, Name: "main"}}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 9, "since main, with.proto no longer checks the step against a contract"},
	})
}

func TestCheck_BaseIncludeProblem(t *testing.T) {
	dir := t.TempDir()
	base := writeWorkflow(t, dir, "base.yml", "name: w\njobs:\n- name: J\n  steps:\n  - include: missing.yml\n")
	head := writeWorkflow(t, dir, "head.yml", baseWorkflow)
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 0, "main: the workflow there could not be read, so it is not compared with"},
	})
}

func TestCheck_BaseAfterAStepNotWritten(t *testing.T) {
	// A step that is not written is left out of the comparison, and the
	// warning is told on the step that changed.
	dir := t.TempDir()
	const steps = "name: w\njobs:\n- name: J\n  steps:\n  -\n  - name: Read\n    uses: http\n    with:\n      url: http://localhost\n      get: /\n"
	base := writeWorkflow(t, dir, "base.yml", steps+"    test: res.code == 200 && res.body.ok\n")
	head := writeWorkflow(t, dir, "head.yml", steps+"    test: res.code == 200\n")
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	var got []Finding
	for _, f := range findings {
		if strings.Contains(f.Message, "since main") {
			got = append(got, f)
		}
	}
	if len(got) != 1 || got[0].Line != 11 || got[0].Where != `job 0 "J", step 1 "Read"` {
		t.Errorf("findings = %v, want one on line 11 of step 1 \"Read\"", findings)
	}
}

func TestCheck_BaseIterationEmptied(t *testing.T) {
	dir := t.TempDir()
	const step = "name: w\njobs:\n- name: J\n  steps:\n  - name: Read\n    uses: http\n    with:\n      url: http://localhost\n      get: /\n    test: res.code == 200\n"
	base := writeWorkflow(t, dir, "base.yml", step+"    iteration:\n    - id: 1\n    - id: 2\n")
	head := writeWorkflow(t, dir, "head.yml", step+"    iteration: []\n")
	opts := checkActions
	opts.Base = &Base{Path: base, Name: "main"}
	findings, err := Check(head, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkFindings(t, findings, []want{
		{SeverityWarning, 11, "since main, iteration removed, which had 2 entries"},
	})
}

func TestCheck_BaseIncludesTheWorkTree(t *testing.T) {
	// The earlier version includes a file of the work tree by its absolute
	// path, which is read as it is now: it is not compared. A file out of
	// the repository is the same for both versions, and is read.
	repository, tree, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	const step = "- name: S\n  uses: http\n  with:\n    url: http://localhost\n    get: /\n  test: res.code == 200\n"
	inRepo := writeWorkflow(t, repository, "steps.yml", step)
	outside := writeWorkflow(t, elsewhere, "steps.yml", step)
	head := writeWorkflow(t, repository, "w.yml", baseWorkflow)

	for _, tt := range []struct {
		include string
		want    []want
	}{
		{inRepo, []want{{SeverityWarning, 0, "main: the workflow there could not be read, so it is not compared with: it includes " + inRepo + ", which is read as it is now"}}},
		{outside, []want{
			{SeverityWarning, 3, `since main, step "S" removed, which tested res.code == 200`},
			{SeverityWarning, 19, `since main, step "S" removed, which tested res.code == 200`},
		}},
	} {
		base := writeWorkflow(t, tree, "w.yml", "name: shop\njobs:\n- name: Checkout\n  steps:\n  - include: "+tt.include+"\n- name: Refund\n  steps:\n  - include: "+tt.include+"\n")
		opts := checkActions
		opts.Base = &Base{Path: base, Name: "main", Tree: tree, Repository: repository}
		findings, err := Check(head, opts)
		if err != nil {
			t.Fatal(err)
		}
		var got []Finding
		for _, f := range findings {
			if strings.Contains(f.Message, "main") {
				got = append(got, f)
			}
		}
		checkFindings(t, got, tt.want)
	}
}

func TestCheck_BaseIncludesTheWorkTreeTold(t *testing.T) {
	// A file of the repository read through a link to one out of it, and
	// a repository given relative to the directory the check runs in, are
	// of the work tree too.
	repository, elsewhere := t.TempDir(), t.TempDir()
	// The tree is beside the link, and the repository has a directory of
	// its name, which a path through the link reads.
	tree := filepath.Join(elsewhere, "base")
	if err := os.MkdirAll(tree, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repository, "base"), 0o700); err != nil {
		t.Fatal(err)
	}
	const step = "- name: S\n  uses: http\n  with:\n    url: http://localhost\n    get: /\n  test: res.code == 200\n"
	outside := writeWorkflow(t, elsewhere, "steps.yml", step)
	link := filepath.Join(repository, "link.yml")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	inRepo := writeWorkflow(t, repository, "steps.yml", step)
	head := writeWorkflow(t, repository, "w.yml", baseWorkflow)
	// A link out of the repository to a directory in it, and .. after it.
	if err := os.MkdirAll(filepath.Join(repository, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(elsewhere, "sub")
	if err := os.Symlink(filepath.Join(repository, "sub"), dirLink); err != nil {
		t.Fatal(err)
	}
	writeWorkflow(t, elsewhere, "steps.yml", step)
	writeWorkflow(t, filepath.Join(repository, "base"), "steps.yml", step)

	for _, tt := range []struct {
		name, include, repository string
	}{
		{"a link to a file out of it", link, repository},
		{"a link to a directory of it, and ..", dirLink + "/../steps.yml", repository},
		{"a path that names the tree but leads to the repository", dirLink + "/../" + filepath.Base(tree) + "/steps.yml", repository},
		{"a repository given as .", inRepo, "."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(repository)
			base := writeWorkflow(t, tree, "w.yml", "name: shop\njobs:\n- name: Checkout\n  steps:\n  - include: "+tt.include+"\n")
			opts := checkActions
			opts.Base = &Base{Path: base, Name: "main", Tree: tree, Repository: tt.repository}
			findings, err := Check(head, opts)
			if err != nil {
				t.Fatal(err)
			}
			var got []Finding
			for _, f := range findings {
				if strings.Contains(f.Message, "main") {
					got = append(got, f)
				}
			}
			checkFindings(t, got, []want{{SeverityWarning, 0, "main: the workflow there could not be read, so it is not compared with: it includes"}})
		})
	}
}

func TestCheck_BaseUsesAnActionOfTheWorkTree(t *testing.T) {
	// A local action named by an absolute path in the repository has its
	// action.yml read as it is now, so the versions are not compared. One
	// named relative to the workflow is read from the tree.
	repository, tree := t.TempDir(), t.TempDir()
	for _, dir := range []string{repository, tree} {
		if err := os.MkdirAll(filepath.Join(dir, "rpc"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rpc", "action.yml"), []byte("params: [addr]\nruns:\n  using: binary\n  path: rpc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	workflow := func(uses string) string {
		return "name: a\njobs:\n- name: J\n  steps:\n  - name: Call\n    uses: " + uses + "\n    with:\n      addr: localhost:1\n    test: res.ok\n"
	}
	for _, tt := range []struct {
		uses string
		want []want
	}{
		{filepath.Join(repository, "rpc"), []want{{SeverityWarning, 0, "main: the workflow there could not be read, so it is not compared with: it uses the action " + filepath.Join(repository, "rpc")}}},
		{"./rpc", nil},
	} {
		head := writeWorkflow(t, repository, "w.yml", workflow(tt.uses))
		base := writeWorkflow(t, tree, "w.yml", workflow(tt.uses))
		opts := CheckOptions{Actions: []string{"http"}, Manifest: actionref.ReadManifest, Base: &Base{Path: base, Name: "main", Tree: tree, Repository: repository}}
		findings, err := Check(head, opts)
		if err != nil {
			t.Fatal(err)
		}
		checkFindings(t, findings, tt.want)
	}
}

func TestCheck_BaseUsesAnActionThroughLinks(t *testing.T) {
	// An action out of the repository whose action.yml is a link to one of
	// it reads the work tree; one named through a link and .. is read from
	// the directory that cleaning the path gives, out of it.
	repository, tree, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	const manifest = "params: [addr]\nruns:\n  using: binary\n  path: rpc\n"
	for _, dir := range []string{filepath.Join(repository, "rpc"), filepath.Join(repository, "sub"), filepath.Join(elsewhere, "rpc"), filepath.Join(elsewhere, "linked")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(repository, "rpc", "action.yml"), filepath.Join(elsewhere, "rpc", "action.yml")} {
		if err := os.WriteFile(f, []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(repository, "rpc", "action.yml"), filepath.Join(elsewhere, "linked", "action.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repository, "sub"), filepath.Join(elsewhere, "link")); err != nil {
		t.Fatal(err)
	}
	workflow := func(uses string) string {
		return "name: a\njobs:\n- name: J\n  steps:\n  - name: Call\n    uses: " + uses + "\n    with:\n      addr: localhost:1\n    test: res.ok\n"
	}
	for _, tt := range []struct {
		uses string
		want []want
	}{
		{filepath.Join(elsewhere, "linked"), []want{{SeverityWarning, 0, "it uses the action " + filepath.Join(elsewhere, "linked")}}},
		{elsewhere + "/link/../rpc", nil},
	} {
		head := writeWorkflow(t, repository, "w.yml", workflow(tt.uses))
		base := writeWorkflow(t, tree, "w.yml", workflow(tt.uses))
		opts := CheckOptions{Actions: []string{"http"}, Manifest: actionref.ReadManifest, Base: &Base{Path: base, Name: "main", Tree: tree, Repository: repository}}
		findings, err := Check(head, opts)
		if err != nil {
			t.Fatal(err)
		}
		checkFindings(t, findings, tt.want)
	}
}
