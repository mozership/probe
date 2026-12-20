package loosening

import (
	"reflect"
	"testing"
	"time"
)

func step(name, test string) Step {
	return Step{Name: name, Uses: "http", Test: test, Timeout: 30 * time.Second}
}

func one(steps ...Step) Workflow {
	return Workflow{Jobs: []Job{{Name: "Checkout", Steps: steps}}}
}

func TestCompare_Tests(t *testing.T) {
	tests := []struct {
		name       string
		base, head string
		want       []string
	}{
		{"same", `res.code == 201`, `res.code == 201`, nil},
		{"spacing and parentheses", `res.code == 201 && res.body.ok`, `(res.code==201) and res.body.ok`, nil},
		{"removed", `res.code == 201`, ``, []string{"test removed, which was res.code == 201"}},
		{"added", ``, `res.code == 201`, nil},
		{"a condition added", `res.code == 201`, `res.code == 201 && res.body.ok`, nil},
		{"a condition removed", `res.code == 201 && res.body.total == 1200`, `res.code == 201`,
			[]string{"test loosened, no longer checking res.body.total == 1200"}},
		{"a bound eased", `res.body.rate >= 0.99`, `res.body.rate >= 0.9`,
			[]string{"test loosened to res.body.rate >= 0.9, from res.body.rate >= 0.99"}},
		{"an equality made a range", `res.code == 201`, `res.code < 500`,
			[]string{"test loosened to res.code < 500, from res.code == 201"}},
		{"a bound tightened", `res.body.rate >= 0.9`, `res.body.rate > 0.95`, nil},
		{"a bound written the other way", `res.time < 500`, `500 > res.time`, nil},
		{"> made >=", `res.n > 3`, `res.n >= 3`, []string{"test loosened to res.n >= 3, from res.n > 3"}},
		{"!= of a number it passed", `res.code == 201`, `res.code != 500`,
			[]string{"test loosened to res.code != 500, from res.code == 201"}},
		{"another value", `res.code == 201`, `res.code == 200`,
			[]string{"test changed to res.code == 200, from res.code == 201"}},
		{"a condition replaced", `res.body.id == "a1"`, `res.body.name == "a"`,
			[]string{`test changed to check res.body.name == "a", no longer checking res.body.id == "a1"`}},
		{"a condition repeated and one removed", `res.ok && res.ok`, `res.ok`,
			[]string{"test loosened, no longer checking res.ok"}},
		{"a range narrowed, its bounds in another order", `res.n >= 0 && res.n <= 10`, `res.n <= 9 && res.n >= 1`, nil},
		{"a range widened at one end", `res.n >= 0 && res.n <= 10`, `res.n <= 20 && res.n >= 0`,
			[]string{"test loosened to res.n <= 20 && res.n >= 0, from res.n >= 0 && res.n <= 10"}},
		{"a range made one bound", `res.code >= 200 && res.code < 300`, `res.code < 500`,
			[]string{"test loosened to res.code < 500, from res.code >= 200 && res.code < 300"}},
		{"an end left out by !=", `res.n > 0`, `res.n >= 0 && res.n != 0`, nil},
		{"an end left out by != made closed", `res.n >= 0 && res.n != 0`, `res.n >= 0`,
			[]string{"test loosened, no longer checking res.n != 0"}},
		{"the one number of a range left out", `res.n == 3 && res.n != 3`, `res.n == 4 && res.n != 4`, nil},
		{"a range moved", `res.n >= 0 && res.n <= 10`, `res.n >= 5 && res.n <= 15`,
			[]string{"test changed to res.n >= 5 && res.n <= 15, from res.n >= 0 && res.n <= 10"}},
		{"a bound of one thing removed and of another added", `res.n >= 1 && res.ok`, `res.m >= 1 && res.ok`,
			[]string{"test changed to check res.m >= 1, no longer checking res.n >= 1"}},
		{"an integer at 2^53 made a float", `res.n == 9007199254740992`, `res.n == 9007199254740992.0`,
			[]string{"test changed to check res.n == 9007199254740992.0, no longer checking res.n == 9007199254740992"}},
		{"numbers too large to tell apart", `res.n >= 9007199254740993`, `res.n >= 9007199254740992`,
			[]string{"test changed to check res.n >= 9007199254740992, no longer checking res.n >= 9007199254740993"}},
		{"an integer made a float", `type(res.code) != type(1)`, `type(res.code) != type(1.0)`,
			[]string{"test changed to check type(res.code) != type(1.0), no longer checking type(res.code) != type(1)"}},
		{"a bound written as a float", `res.n >= 2`, `res.n >= 2.0`, nil},
		{"an integer made a float in what a bound compares", `count([res.code], type(#) != type(1)) == 0`, `count([res.code], type(#) != type(1.0)) == 0`,
			[]string{"test changed to check count([res.code], type(#) != type(1.0)) == 0, no longer checking count([res.code], type(#) != type(1)) == 0"}},
		{"does not parse", `res.code == 201`, `res.code ==`,
			[]string{"test changed to res.code ==, from res.code == 201"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := messages(Compare(one(step("Place order", tt.base)), one(step("Place order", tt.head))))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Compare() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCompare_Step(t *testing.T) {
	base := step("Query", `res.code == 200`)
	tests := []struct {
		name string
		edit func(b, h *Step)
		want []Change
	}{
		{"skipif added", func(_, h *Step) { h.SkipIf = `env.CI == "true"` },
			[]Change{{0, 0, "skipif", `skipif added, so the step may not run: env.CI == "true"`}}},
		{"skipif changed", func(b, h *Step) { b.SkipIf = `vars.a`; h.SkipIf = `vars.a || vars.b` },
			[]Change{{0, 0, "skipif", "skipif changed to vars.a || vars.b, from vars.a"}}},
		{"skipif written apart in spacing", func(b, h *Step) { b.SkipIf = `vars.a==1`; h.SkipIf = `vars.a == 1` }, nil},
		{"skipif removed", func(b, _ *Step) { b.SkipIf = `vars.a` }, nil},
		{"retry added", func(_, h *Step) { h.Retry = &Retry{MaxAttempts: 3, Interval: 2 * time.Second} },
			[]Change{{0, 0, "retry", "retry added, with 3 attempts"}}},
		{"retry of one attempt added", func(_, h *Step) { h.Retry = &Retry{MaxAttempts: 1} }, nil},
		{"retry raised", func(b, h *Step) {
			b.Retry = &Retry{MaxAttempts: 2, Interval: time.Second}
			h.Retry = &Retry{MaxAttempts: 5, Interval: 3 * time.Second}
		}, []Change{
			{0, 0, "retry.max_attempts", "retry.max_attempts raised to 5, from 2"},
			{0, 0, "retry.interval", "retry.interval raised to 3s, from 1s"},
		}},
		{"retry lowered", func(b, h *Step) {
			b.Retry = &Retry{MaxAttempts: 5}
			h.Retry = &Retry{MaxAttempts: 2}
		}, nil},
		{"timeout raised", func(_, h *Step) { h.Timeout = time.Minute },
			[]Change{{0, 0, "timeout", "timeout raised to 1m0s, from 30s"}}},
		{"timeout lowered", func(_, h *Step) { h.Timeout = time.Second }, nil},
		{"wait added", func(_, h *Step) { h.Wait = "5s" },
			[]Change{{0, 0, "wait", "wait added: 5s"}}},
		{"wait raised", func(b, h *Step) { b.Wait = "1s"; h.Wait = "10" },
			[]Change{{0, 0, "wait", "wait raised to 10s, from 1s"}}},
		{"wait lowered", func(b, h *Step) { b.Wait = "10s"; h.Wait = "1s" }, nil},
		{"wait of a template changed", func(b, h *Step) { b.Wait = "{{ vars.w }}"; h.Wait = "{{ vars.x }}" },
			[]Change{{0, 0, "wait", "wait changed to {{ vars.x }}, from {{ vars.w }}"}}},
		{"iteration with fewer entries", func(b, h *Step) {
			b.Iteration = &Iteration{Entries: 5}
			h.Iteration = &Iteration{Entries: 3}
		}, []Change{{0, 0, "iteration", "iteration has 3 entries, from 5"}}},
		{"iteration with more entries", func(b, h *Step) {
			b.Iteration = &Iteration{Entries: 3}
			h.Iteration = &Iteration{Entries: 5}
		}, nil},
		{"iteration of a template added", func(_, h *Step) { h.Iteration = &Iteration{Expr: "{{ [] }}"} },
			[]Change{{0, 0, "iteration", "iteration added: {{ [] }}, so the step runs once for each entry it gives, and not at all for none"}}},
		{"iteration of entries added", func(_, h *Step) { h.Iteration = &Iteration{Entries: 2} }, nil},
		{"iteration removed", func(b, _ *Step) { b.Iteration = &Iteration{Entries: 1} },
			[]Change{{0, 0, "iteration", "iteration removed, which had 1 entry"}}},
		{"iteration read from another file", func(b, h *Step) {
			b.Iteration = &Iteration{Expr: "{{ parse_json(file('all.json')) }}"}
			h.Iteration = &Iteration{Expr: "{{ parse_json(file('few.json')) }}"}
		}, []Change{{0, 0, "iteration", "iteration changed to {{ parse_json(file('few.json')) }}, from {{ parse_json(file('all.json')) }}"}}},
		{"history removed", func(b, _ *Step) { b.History = "account" },
			[]Change{{0, 0, "history", "history removed, which recorded the step in account"}}},
		{"contract removed", func(b, h *Step) { b.Contracts = []string{"openapi"}; h.Test = "" },
			[]Change{
				{0, 0, "test", "test removed, which was res.code == 200"},
				{0, 0, "with.openapi", "with.openapi no longer checks the step against a contract"},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, h := base, base
			tt.edit(&b, &h)
			got := Compare(one(b), one(h))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Compare() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCompare_Job(t *testing.T) {
	steps := []Step{step("Search", `res.code == 200`)}
	tests := []struct {
		name       string
		base, head Job
		want       []Change
	}{
		{"skipif added",
			Job{Name: "Load", Steps: steps},
			Job{Name: "Load", SkipIf: "vars.quick", Steps: steps},
			[]Change{{0, -1, "skipif", "skipif added, so the job may not run: vars.quick"}}},
		{"repeat removed",
			Job{Name: "Load", Repeat: &Repeat{Count: 100}, Steps: steps},
			Job{Name: "Load", Steps: steps},
			[]Change{{0, -1, "repeat", "repeat removed, which ran the job 100 times"}}},
		{"repeat added with a count of 0",
			Job{Name: "Load", Steps: steps},
			Job{Name: "Load", Repeat: &Repeat{Count: 0}, Steps: steps},
			[]Change{{0, -1, "repeat.count", "repeat.count lowered to 0, from 1"}}},
		{"repeat added with a test",
			Job{Name: "Load", Steps: steps},
			Job{Name: "Load", Repeat: &Repeat{Count: 10, Test: "true"}, Steps: steps},
			[]Change{{0, -1, "repeat.test", "repeat.test added, which decides whether the job passes in place of the tests of its steps: true"}}},
		{"repeat.test added to a repeat",
			Job{Name: "Load", Repeat: &Repeat{Count: 10}, Steps: steps},
			Job{Name: "Load", Repeat: &Repeat{Count: 10, Test: "steps.s.success_rate >= 0.5"}, Steps: steps},
			[]Change{{0, -1, "repeat.test", "repeat.test added, which decides whether the job passes in place of the tests of its steps: steps.s.success_rate >= 0.5"}}},
		{"repeat added without a test", Job{Name: "Load", Steps: steps}, Job{Name: "Load", Repeat: &Repeat{Count: 10}, Steps: steps}, nil},
		{"repeat lowered and its test eased",
			Job{Name: "Load", Repeat: &Repeat{Count: 100, Test: "steps.s.success_rate >= 0.99", BaselineTest: "steps.s.rt.p95 < 300"}, Steps: steps},
			Job{Name: "Load", Repeat: &Repeat{Count: 10, Test: "steps.s.success_rate >= 0.9"}, Steps: steps},
			[]Change{
				{0, -1, "repeat.count", "repeat.count lowered to 10, from 100"},
				{0, -1, "repeat.test", "repeat.test loosened to steps.s.success_rate >= 0.9, from steps.s.success_rate >= 0.99"},
				{0, -1, "repeat.baseline_test", "repeat.baseline_test removed, which was steps.s.rt.p95 < 300"},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Compare(Workflow{Jobs: []Job{tt.base}}, Workflow{Jobs: []Job{tt.head}})
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Compare() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCompare_Removed(t *testing.T) {
	base := Workflow{Jobs: []Job{
		{Name: "Checkout", Steps: []Step{
			step("Login", `res.code == 200`),
			step("Place order", `res.code == 201`),
			{Uses: "shell", Timeout: 30 * time.Second},
		}},
		{Name: "Refund", Steps: []Step{step("Refund", `res.code == 200`), step("Mail", "")}},
	}}
	head := Workflow{Jobs: []Job{
		{Name: "Checkout", Steps: []Step{
			step("Log in", `res.code == 200`),
			{Uses: "shell", Timeout: 30 * time.Second},
		}},
	}}
	want := []Change{
		{0, -1, "", `step "Login" removed, which tested res.code == 200`},
		{0, -1, "", `step "Place order" removed, which tested res.code == 201`},
		{-1, -1, "", `job "Refund" removed, with 2 steps and 1 test`},
	}
	if got := Compare(base, head); !reflect.DeepEqual(got, want) {
		t.Errorf("Compare() = %+v, want %+v", got, want)
	}
}

func TestCompare_Matching(t *testing.T) {
	// Steps are matched by id before name, and moved steps keep their
	// pair; a job is matched by id when renamed.
	base := Workflow{Jobs: []Job{
		{Name: "A", ID: "a", Steps: []Step{
			{ID: "x", Name: "First", Uses: "http", Test: "res.code == 200"},
			{Name: "Second", Uses: "http", Test: "res.code == 201"},
		}},
	}}
	head := Workflow{Jobs: []Job{
		{Name: "Renamed", ID: "a", Steps: []Step{
			{Name: "Second", Uses: "http", Test: "res.code == 201"},
			{ID: "x", Name: "First, renamed", Uses: "http", Test: "res.code < 300"},
		}},
	}}
	want := []Change{{0, 1, "test", "test loosened to res.code < 300, from res.code == 200"}}
	if got := Compare(base, head); !reflect.DeepEqual(got, want) {
		t.Errorf("Compare() = %+v, want %+v", got, want)
	}
}

func messages(changes []Change) []string {
	var out []string
	for _, c := range changes {
		out = append(out, c.Message)
	}
	return out
}
