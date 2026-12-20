package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

// A run with --mutate is tested end to end in e2e, as a run here cannot
// start the process of a built-in action.
func TestCmd_mutate(t *testing.T) {
	w := filepath.Join(t.TempDir(), "w.yml")
	const workflow = "name: w\njobs:\n- name: J\n  steps:\n  - name: Echo\n    uses: shell\n    with:\n      cmd: echo hi\n    test: res.code < 500\n"
	if err := os.WriteFile(w, []byte(workflow), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name       string
		args       []string
		code       int
		contains   string
		errContain string
	}{
		{"with a subcommand", []string{"probe", "check", "--mutate", w}, probe.ExitConfigError, "", "--mutate can only be used to run a workflow"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.code {
				t.Errorf("start(%v) = %d, want %d; stdout: %s; stderr: %s", tt.args, code, tt.code, c.outWriter, c.errWriter)
			}
			out := fmt.Sprintf("%s", c.outWriter)
			if !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}
