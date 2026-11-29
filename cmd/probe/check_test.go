package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_check(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	clean := write("clean.yml", "name: clean\njobs:\n- name: J\n  steps:\n  - uses: hello\n    test: res.status == 0\n")
	weak := write("weak.yml", "name: weak\njobs:\n- name: J\n  steps:\n  - uses: shell\n    with:\n      cmd: echo\n")
	broken := write("broken.yml", "name: broken\njobs:\n- name: J\n  steps:\n  - uses: htp\n    test: res.code == 0\n")
	// A workflow split into three files, which only read together have
	// what a workflow needs.
	head := write("head.yml", "name: split\n")
	vars := write("vars.yml", "vars:\n  who: x\n")
	jobs := write("jobs.yml", "jobs:\n- name: J\n  steps:\n  - uses: hello\n    with:\n      name: \"{{vars.who}}\"\n    test: res.status == 0\n")
	notes := write("notes.txt", "name: notes\n")

	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{"a workflow with nothing wrong", []string{"probe", "check", clean}, 0, "No problems found", ""},
		{"a workflow with warnings only", []string{"probe", "check", weak}, 0, "0 errors, 1 warning", ""},
		{"a workflow with an error", []string{"probe", "check", broken}, probe.ExitConfigError, `unknown action "htp"; did you mean "http"?`, ""},
		{"no workflow", []string{"probe", "check"}, probe.ExitConfigError, "", "workflow file is required"},
		{"files given apart", []string{"probe", "check", head, vars, jobs}, 0, "No problems found", ""},
		{"files given apart and with commas", []string{"probe", "check", head + "," + vars, jobs}, 0, "No problems found", ""},
		{"one of the files alone", []string{"probe", "check", head}, probe.ExitConfigError, head + ": error: configuration error in decode_yaml", ""},
		{"files that both have jobs", []string{"probe", "check", weak, clean}, 0, clean + ":2: warning: jobs replaces the jobs of " + weak + ":2, which do not run", ""},
		{"a file named that is not YAML", []string{"probe", "check", clean, notes}, probe.ExitConfigError, "", "notes.txt: not a YAML file"},
		{"a second file that does not exist", []string{"probe", "check", clean, filepath.Join(dir, "none.yml")}, probe.ExitConfigError, "", "none.yml: no such file"},
		{"a workflow that does not exist", []string{"probe", "check", filepath.Join(dir, "none.yml")}, probe.ExitConfigError, "", "no such file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d; stdout: %s; stderr: %s", tt.args, code, tt.expectCode, c.outWriter, c.errWriter)
			}
			if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}
