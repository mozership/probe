package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actions"
)

func TestCmd_guide(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{"list topics", []string{"probe", "guide"}, 0, "Usage: probe guide <topic>", ""},
		{"print a page", []string{"probe", "guide", "yaml"}, 0, "# YAML Configuration Reference", ""},
		{"print an action page", []string{"probe", "guide", "actions/shell"}, 0, "# Shell Action", ""},
		{"unknown topic", []string{"probe", "guide", "nope"}, probe.ExitConfigError, "", "unknown guide topic: nope"},
		{"mistyped topic", []string{"probe", "guide", "htpp"}, probe.ExitConfigError, "", `unknown guide topic: htpp; did you mean "http"?`},
		{"a workflow that is not there", []string{"probe", "guide", "yaml", "none.yml"}, probe.ExitConfigError, "", "workflow file none.yml:"},
		{"three arguments", []string{"probe", "guide", "yaml", "a.yml", "b.yml"}, probe.ExitConfigError, "", "guide takes a topic or an action, and a workflow file, not 3 arguments"},
		{"a local action", []string{"probe", "guide", "./testdata/guide-action"}, 0, "# guide-action", ""},
		{"a name of the workflow", []string{"probe", "guide", "mine", "testdata/guide-action/workflow.yml"}, 0, "> The local action in ", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}
			if out := fmt.Sprintf("%s", c.outWriter); tt.contains != "" && !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %.200s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); tt.errContain != "" && !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}

// TestGuide_EveryActionHasAPage keeps the built-in actions and the guide in
// step: an action added without a reference page fails here.
func TestGuide_EveryActionHasAPage(t *testing.T) {
	for _, name := range actions.Names() {
		if _, err := probe.Guide(name); err != nil {
			t.Errorf("built-in action %q has no guide page: %v", name, err)
		}
	}
}

// TestGuide_EveryActionPageIsBuiltIn checks the other way: a page under
// Actions is that of a built-in action, an external one being read from
// its repository.
func TestGuide_EveryActionPageIsBuiltIn(t *testing.T) {
	builtin := make(map[string]bool)
	for _, name := range actions.Names() {
		builtin[name] = true
	}
	for _, topic := range probe.GuideTopics() {
		if topic.Group == "Actions" && !builtin[topic.Name] {
			t.Errorf("guide topic %q is listed under Actions but is no built-in action", topic.Name)
		}
	}
}
