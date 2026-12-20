package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/mutation"
	"github.com/mozership/probe/internal/outcome"
)

func TestStep_mutate(t *testing.T) {
	// The test is evaluated again in the context it held in, so what it
	// reads besides res, such as vars, is as it was.
	st := &stepRun{
		Step: &Step{Test: "res.code < vars.limit"},
		expr: &expr.Expr{},
		ctx: StepContext{
			Vars: map[string]any{"limit": 500},
			Res:  map[string]any{"code": 200, "body": map[string]any{"id": 1}},
		},
	}
	got := st.mutate()
	if got == nil {
		t.Fatal("mutate() = nil")
	}
	want := []mutation.Survivor{
		{Path: "res.code", Change: "increased by 1"},
		{Path: "res.code", Change: "decreased by 1"},
		{Path: "res.code", Change: "changed to 0"},
		{Path: "res.code", Change: "changed to 404"},
	}
	if !slices.Equal(got.Survivors, want) {
		t.Errorf("survivors = %v, want %v", got.Survivors, want)
	}
	if !slices.Equal(got.Unread, []string{"res.body"}) {
		t.Errorf("unread = %v, want [res.body]", got.Unread)
	}
	if st.ctx.Res["code"] != 200 {
		t.Errorf("res changed: %v", st.ctx.Res)
	}
}

func TestStep_mutate_NoTest(t *testing.T) {
	st := &stepRun{Step: &Step{}, expr: &expr.Expr{}, ctx: StepContext{Res: map[string]any{"code": 200}}}
	if got := st.mutate(); got != nil {
		t.Errorf("mutate() = %+v, want nil", got)
	}
}

func TestStep_verdict_Mutate(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mutate bool
		test   string
		want   bool
	}{
		{"with --mutate", true, "res.code == 200", true},
		{"without --mutate", false, "res.code == 200", false},
		{"a test that failed", true, "res.code == 201", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			jCtx := &JobContext{runEnv: &runEnv{Printer: newBufferPrinter(), Outcome: outcome.New()}}
			jCtx.Mutate = tt.mutate
			jCtx.CurrentJobID = "job-1"
			jCtx.Outcome.Jobs["job-1"] = &outcome.Job{JobID: "job-1"}
			st := &stepRun{Step: &Step{Test: tt.test}, expr: &expr.Expr{}, ctx: StepContext{Res: map[string]any{"code": 200}}}
			result := st.createStepResult("s", jCtx, st.verdict(jCtx))
			if got := result.Mutation != nil; got != tt.want {
				t.Errorf("Mutation = %+v, want one: %t", result.Mutation, tt.want)
			}
		})
	}
}

func TestStep_handleRepeatExecution_Mutate(t *testing.T) {
	// The counter keeps what came of the first run the test held in.
	step := &stepRun{Step: &Step{Test: "res.code < 500"}, idx: 0, expr: &expr.Expr{}}
	jCtx := &JobContext{
		runEnv:       &runEnv{Printer: newBufferPrinter(), Outcome: outcome.New()},
		repeat:       &jobRepeat{counters: make(map[int]outcome.RepeatCounter), total: 3},
		CurrentJobID: "job-1",
	}
	jCtx.Mutate = true
	jCtx.Outcome.Jobs["job-1"] = &outcome.Job{JobID: "job-1"}
	for i, code := range []int{503, 200, 499} {
		jCtx.RepeatCurrent = i
		step.ctx = StepContext{Res: map[string]any{"code": code}}
		step.handleRepeatExecution(jCtx, "Repeat Step", false)
	}
	m := jCtx.repeat.counters[0].Mutation
	if m == nil {
		t.Fatal("counter.Mutation = nil")
	}
	// 200 increased by 1 is let through, where 499 increased by 1 is not:
	// the run of 200 was the one changed, and the run of 499 after it left
	// it as it was.
	if !slices.Contains(m.Survivors, mutation.Survivor{Path: "res.code", Change: "increased by 1"}) {
		t.Errorf("survivors = %v, want those of 200", m.Survivors)
	}
}

func TestBuildMutationReport(t *testing.T) {
	m := mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": "s3cr3t-value"})
	got := buildMutationReport(&mutation.Result{
		Mutants: 5, Read: 3, Killed: 2,
		Survivors: []mutation.Survivor{{Path: "res.body.s3cr3t-value", Change: "changed to s3cr3t-value"}},
		Unread:    []string{"res.headers"},
	}, m)
	if got.Mutants != 5 || got.Read != 3 || got.Killed != 2 || len(got.Survivors) != 1 || got.Unread[0] != "res.headers" {
		t.Fatalf("buildMutationReport() = %+v", got)
	}
	if strings.Contains(got.Survivors[0].Path, "s3cr3t-value") || strings.Contains(got.Survivors[0].Change, "s3cr3t-value") {
		t.Errorf("survivor = %+v, want the secret masked", got.Survivors[0])
	}
	if buildMutationReport(nil, m) != nil {
		t.Error("buildMutationReport(nil) != nil")
	}
}

func TestStep_mutate_DumpFalse(t *testing.T) {
	// An action that keeps its response out of the output is not changed:
	// the paths would tell the keys of its response.
	st := &stepRun{
		Step: &Step{Test: "len(res.body) > 0"},
		expr: &expr.Expr{},
		ctx:  StepContext{Res: map[string]any{"dump": false, "body": map[string]any{"s3cr3t-key": 1}}},
	}
	if got := st.mutate(); got != nil {
		t.Errorf("mutate() = %+v, want nil", got)
	}
}
