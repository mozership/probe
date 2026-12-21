package display

import (
	"strings"
	"testing"

	"github.com/fatih/color"
	"github.com/mozership/probe/internal/difference"
	"github.com/mozership/probe/internal/mutation"
	"github.com/mozership/probe/internal/outcome"
)

func TestByPath(t *testing.T) {
	got := byPath([]mutation.Survivor{
		{Path: "res.body", Change: "emptied"},
		{Path: "res.body.id", Change: "increased by 1"},
		{Path: "res.body", Change: "removed"},
	})
	if len(got) != 2 || got[0].path != "res.body" || len(got[0].changes) != 2 || got[1].path != "res.body.id" {
		t.Errorf("byPath() = %+v, want res.body with both of its changes, then res.body.id", got)
	}
}

func TestRenderer_writeMutation(t *testing.T) {
	defer func(was bool) { color.NoColor = was }(color.NoColor)
	color.NoColor = true
	r := NewRenderer(nil, nil, nil)
	for _, tt := range []struct {
		name string
		m    *mutation.Result
		want string
	}{
		{
			name: "changes let through",
			m: &mutation.Result{Mutants: 20, Read: 6, Survivors: []mutation.Survivor{
				{Path: "res.code", Change: "changed to 201"},
				{Path: "res.code", Change: "changed to 404"},
				{Path: "res.body.email", Change: "removed"},
			}, Unread: []string{"res.headers"}, Untried: 3},
			want: " 0. ✓  s\n" +
				"       △ The test lets through 3 of 6 changes of the fields it reads:\n" +
				"         res.code changed to 201, changed to 404\n" +
				"         res.body.email removed\n" +
				"         It does not read res.headers\n" +
				"         3 more changes were not tried\n",
		},
		{
			name: "every change noticed",
			m:    &mutation.Result{Mutants: 6, Read: 6, Killed: 6},
			want: " 0. ✓  s\n" +
				"       ✓ The test notices each of 6 changes of the fields it reads\n",
		},
		{
			name: "every change tried noticed",
			m:    &mutation.Result{Mutants: 500, Read: 500, Killed: 500, Untried: 20},
			want: " 0. ✓  s\n" +
				"       ✓ The test notices each of the 500 changes tried of the fields it reads\n" +
				"         20 more changes were not tried\n",
		},
		{
			name: "not checked",
			want: " 0. ✓  s\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := r.stepResultsText("", []outcome.Step{{Name: "s", Status: outcome.StatusSuccess, Mutation: tt.m}})
			if got != tt.want {
				t.Errorf("stepResultsText() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestRenderer_writeDifferences(t *testing.T) {
	for _, tt := range []struct {
		name string
		st   outcome.Step
		want string
	}{
		{"not compared", outcome.Step{}, ""},
		{"as the baseline's", outcome.Step{Compared: true}, "       ✓ The response is as the baseline's\n"},
		{"one place", outcome.Step{Compared: true, Differences: []difference.Difference{{Path: "res.code", Change: "changed from 200 to 201"}}},
			"       △ The response differs from the baseline's in 1 place:\n" +
				"         res.code changed from 200 to 201\n"},
	} {
		r := NewRenderer(nil, nil, nil)
		var b strings.Builder
		r.writeDifferences(&b, tt.st)
		if got := b.String(); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
