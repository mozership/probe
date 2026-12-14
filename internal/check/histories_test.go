package check

import (
	"slices"
	"testing"
)

// historyActions are the actions of checkActions, with consistency.
var historyActions = func() CheckOptions {
	o := checkActions
	o.Actions = append(slices.Clone(o.Actions), "consistency")
	o.NeedsNoCheck = []string{"consistency", "hello"}
	return o
}()

func TestCheck_Histories(t *testing.T) {
	tests := []struct {
		name     string
		workflow string
		want     []want
	}{
		{
			name: "a history recorded by jobs the checking job needs",
			workflow: `name: histories
jobs:
- name: Writer
  id: writer
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history:
      name: settings
      op: write
      value: "{{ vars.n }}"
      ok: res.name == "x"
- name: Reader
  id: reader
  needs: [writer]
  steps:
  - name: Read
    uses: hello
    history:
      name: settings
      op: read
      value: "{{ res.name }}"
- name: Verify
  needs: [reader]
  always: true
  steps:
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityWarning, 12, "history.value: vars.n is not defined by the workflow"},
			},
		},
		{
			name: "a history no step records and one no step reads",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history:
      name: settings
      op: write
      value: x
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.setings }}"
  - name: Other
    uses: hello
    with: {name: x}
    history:
      name: other
      op: read
      value: "{{ res.name }}"
`,
			want: []want{
				{SeverityWarning, 9, "history: settings is recorded but no step reads histories.settings"},
				{SeverityError, 16, `with: histories.setings is recorded by no step; a step records it with history: {name: setings, op: ...}; did you mean "settings"?`},
				{SeverityWarning, 21, "history: other is recorded but no step reads histories.other"},
			},
		},
		{
			name: "a history read before every step that records it has run",
			workflow: `name: histories
jobs:
- name: Writer
  id: writer
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x}
- name: Verify
  steps:
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
  - name: Late
    uses: hello
    with: {name: x}
    history: {name: settings, op: read, value: "{{ res.name }}"}
`,
			want: []want{
				{SeverityWarning, 16, `with: histories.settings may not hold every operation, as job 0 "Writer", step 0 "Write" records it, in a job this one does not need; add writer to its needs`},
			},
		},
		{
			name: "a model that has no operation a step records",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: stock, op: write, value: 1}
  - name: Check
    uses: consistency
    with:
      model: counter
      history: "{{ histories.stock }}"
`,
			want: []want{
				{SeverityError, 12, `with.model: a counter has no write, which job 0 "J", step 0 "Write" records in histories.stock; a counter has add, read`},
			},
		},
		{
			name: "res read by what is evaluated before the attempt and an ok that is not a boolean",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history:
      name: settings
      op: write
      value: "{{ res.name }}"
      key: "{{ res.name }}"
      ok: len(res.name)
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityError, 11, "history.value: res is empty here, as the step has not run yet when its history.value is evaluated"},
				{SeverityError, 12, "history.key: res is empty here"},
				{SeverityError, 13, "history.ok:"},
			},
		},
		{
			name: "history expressions that do not parse",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Read
    uses: hello
    with: {name: x}
    history:
      name: settings
      op: read
      value: "{{ res.name == }}"
      ok: res.name ==
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityError, 11, "history.value: template {{ res.name == }}"},
				{SeverityError, 12, "history.ok:"},
			},
		},
		{
			name: "histories read by a name known when the step runs",
			workflow: `name: histories
vars:
  which: settings
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x}
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories[vars.which] }}"
`,
		},
		{
			name: "a job that skips by a history it does not need",
			workflow: `name: histories
jobs:
- name: Writer
  id: writer
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x}
- name: Verify
  skipif: len(histories.settings ?? []) == 0
  steps:
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityWarning, 11, `skipif: histories.settings may not hold every operation, as job 0 "Writer", step 0 "Write" records it, in a job this one does not need; add writer to its needs`},
				{SeverityWarning, 17, `with: histories.settings may not hold every operation`},
			},
		},
		{
			name: "a model given only the operations it has by an expression",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: stock, op: write, value: 1}
  - name: Read
    uses: hello
    with: {name: x}
    history: {name: stock, op: read, value: 1}
  - name: Check
    uses: consistency
    with:
      model: counter
      history: '{{ filter(histories.stock, .op == "read") }}'
`,
		},
		{
			name: "histories read as a whole in a job that does not need the writer",
			workflow: `name: histories
jobs:
- name: Writer
  id: writer
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x}
- name: Verify
  steps:
  - name: Hand them on
    uses: hello
    with:
      name: "{{ histories }}"
`,
			want: []want{
				{SeverityWarning, 15, `with: histories.settings may not hold every operation, as job 0 "Writer", step 0 "Write" records it, in a job this one does not need; add writer to its needs`},
			},
		},
		{
			name: "a model checked against a history written with spaces",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: stock, op: write, value: 1}
  - name: Check
    uses: consistency
    with:
      model: counter
      history: "{{ histories[ 'stock' ] }}"
`,
			want: []want{
				{SeverityError, 12, `with.model: a counter has no write`},
			},
		},
		{
			name: "a model not held to what a later step records",
			workflow: `name: histories
jobs:
- name: J
  id: j
  steps:
  - name: Read
    uses: hello
    with: {name: x}
    history: {name: stock, op: read, value: 1}
  - name: Check
    uses: consistency
    with:
      model: counter
      history: "{{ histories.stock }}"
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: stock, op: write, value: 1}
- name: After
  needs: [j]
  steps:
  - name: Write after
    uses: hello
    with: {name: x}
    history: {name: stock, op: write, value: 2}
`,
			want: []want{
				{SeverityWarning, 14, `with: histories.stock may not hold every operation, as job 0 "J", step 2 "Write" records it after this step`},
			},
		},
		{
			name: "a history read in runs of a job that overlap",
			workflow: `name: histories
jobs:
- name: J
  repeat: {count: 2, interval: 1ms, async: true}
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x}
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityWarning, 14, `with: histories.settings may not hold every operation, as job 0 "J", step 0 "Write" records it in runs of this job that overlap, as it repeats with async; read it in a job that needs this one`},
			},
		},
		{
			name: "a consistency step that records in the history it checks",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Read
    uses: hello
    with: {name: x}
    history: {name: stock, op: read, value: 1}
  - name: Check
    uses: consistency
    with:
      model: counter
      history: "{{ histories.stock }}"
    history: {name: stock, op: write, value: 1}
`,
			want: []want{
				{SeverityWarning, 13, `with: histories.stock may not hold every operation, as job 0 "J", step 1 "Check" records it after this step`},
			},
		},
		{
			name: "a key of a history an alias names",
			workflow: `name: histories
x-history: &h {name: settings, op: write, value: x, okk: false}
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: *h
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityError, 2, `unknown key "okk"; did you mean "ok"?`},
			},
		},
		{
			name: "a consistency step with retry that records in the history it checks",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Check
    uses: consistency
    with:
      model: counter
      history: "{{ histories.stock }}"
    retry: {max_attempts: 2}
    history: {name: stock, op: write, value: 1}
`,
			want: []want{
				{SeverityWarning, 9, `with: histories.stock may not hold every operation, as job 0 "J", step 0 "Check" records it after this step`},
			},
		},
		{
			name: "a key history does not take",
			workflow: `name: histories
jobs:
- name: J
  steps:
  - name: Write
    uses: hello
    with: {name: x}
    history: {name: settings, op: write, value: x, when: always}
  - name: Check
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
`,
			want: []want{
				{SeverityError, 8, "when"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeWorkflow(t, t.TempDir(), "workflow.yml", tt.workflow)
			findings, err := Check(path, historyActions)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkFindings(t, findings, tt.want)
		})
	}
}
