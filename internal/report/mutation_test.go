package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/mask"
)

func TestReport_WriteMarkdown_Mutation(t *testing.T) {
	r := &Report{
		Name: "Mutated", Status: Passed,
		Jobs: []Job{{
			ID: "account", Name: "Account", Status: Passed,
			Steps: []Step{
				{Index: 0, Name: "Loose", Status: Passed, Mutation: &Mutation{
					Mutants: 20, Read: 6, Killed: 16,
					Survivors: []Survivor{{Path: "res.code", Change: "changed to 404"}, {Path: "res.code", Change: "changed to 201"}},
					Unread:    []string{"res.body", "res.headers"},
				}},
				{Index: 1, Name: "Strict", Status: Passed, Mutation: &Mutation{Mutants: 20, Read: 14, Killed: 20}},
				{Index: 2, Name: "Not checked", Status: Passed},
			},
		}},
	}
	var buf bytes.Buffer
	if err := r.WriteMarkdown(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"## What the Tests Let Through",
		"| Account | 0. Loose | 2 of 6 | `res.code` changed to 404, `res.code` changed to 201 | `res.body`, `res.headers` |",
		"| Account | 1. Strict | 0 of 14 |  |  |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown should contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Not checked |") {
		t.Errorf("a step not checked so should not be listed, got:\n%s", out)
	}
}

func TestReport_WriteMarkdown_NoMutation(t *testing.T) {
	r := &Report{Name: "Plain", Status: Passed, Jobs: []Job{{Name: "J", Status: Passed, Steps: []Step{{Name: "S", Status: Passed}}}}}
	var buf bytes.Buffer
	if err := r.WriteMarkdown(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Let Through") {
		t.Errorf("a run without --mutate should have no such section, got:\n%s", buf.String())
	}
}

func TestStep_MutationJSON(t *testing.T) {
	st := Step{Name: "S", Status: Passed, Mutation: &Mutation{Mutants: 3, Read: 2, Killed: 1, Survivors: []Survivor{{Path: "res.code", Change: "changed to 404"}}}}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	want := `"mutation":{"mutants":3,"read":2,"killed":1,"survivors":[{"path":"res.code","change":"changed to 404"}]}`
	if !strings.Contains(string(b), want) {
		t.Errorf("json = %s, want it to contain %s", b, want)
	}
	b, _ = json.Marshal(Step{Name: "S"})
	if strings.Contains(string(b), "mutation") {
		t.Errorf("json = %s, want no mutation", b)
	}
}

func TestCodeSpan(t *testing.T) {
	for s, want := range map[string]string{
		"res.code":          "`res.code`",
		"res.body[\"a`b\"]": "``res.body[\"a`b\"]``",
		"res[\"``\"]":       "```res[\"``\"]```",
		"`x":                "`` `x ``",
	} {
		if got := codeSpan(s); got != want {
			t.Errorf("codeSpan(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestReport_Mask_Mutation(t *testing.T) {
	m := mask.New([]string{"KEY"}, map[string]string{"KEY": "hidden-key"})
	r := &Report{Jobs: []Job{{Steps: []Step{{Mutation: &Mutation{
		Survivors: []Survivor{{Path: "res.body.hidden-key", Change: "changed to hidden-key"}},
		Unread:    []string{"res.hidden-key"},
	}}}}}}
	r.Mask(m)
	mu := r.Jobs[0].Steps[0].Mutation
	for _, s := range []string{mu.Survivors[0].Path, mu.Survivors[0].Change, mu.Unread[0]} {
		if strings.Contains(s, "hidden-key") {
			t.Errorf("%q is not masked", s)
		}
	}
}

func TestReport_WriteMarkdown_MutationUntried(t *testing.T) {
	r := &Report{Jobs: []Job{{Name: "j", Steps: []Step{{Index: 0, Name: "s", Mutation: &Mutation{
		Mutants: 500, Read: 500, Killed: 500, Untried: 20,
	}}}}}}
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "| 0 of 500 (20 more not tried) |") {
		t.Errorf("markdown = %s, want the changes not tried", b.String())
	}
}

func TestReport_WriteMarkdown_MutationMasked(t *testing.T) {
	r := &Report{Jobs: []Job{{Name: "j", Steps: []Step{{Index: 0, Name: "s", Mutation: &Mutation{
		Read: 2, Survivors: []Survivor{{Path: "res.ok", Change: "changed to <redacted>"}},
	}}}}}}
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "`res.ok` changed to &lt;redacted&gt;") {
		t.Errorf("markdown = %s, want the mask shown", b.String())
	}
}
