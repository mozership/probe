package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

// A run with --record and one compared with what it recorded are tested
// end to end in e2e, as a run here cannot start the process of a built-in
// action. These are the flags refused before any job runs.
func TestCmd_record(t *testing.T) {
	dir := t.TempDir()
	w := filepath.Join(dir, "w.yml")
	const workflow = "name: w\njobs:\n- name: J\n  steps:\n  - name: Echo\n    uses: shell\n    with:\n      cmd: echo hi\n    test: res.code == 0\n"
	// A report of a run that recorded no response, as one written without
	// --record is.
	plain := filepath.Join(dir, "plain.json")
	const report = `{"name":"w","started_at":"2026-12-21T00:00:00Z","jobs":[{"id":"job_0","name":"J","steps":[{"index":0,"id":"step_0","name":"Echo","status":"passed"}]}]}`
	for path, data := range map[string]string{w: workflow, plain: report} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name       string
		args       []string
		errContain string
	}{
		{"record with a subcommand", []string{"probe", "check", "--record", w}, "--record can only be used to run a workflow"},
		{"strict with a subcommand", []string{"probe", "check", "--baseline-strict", w}, "--baseline-strict can only be used to run a workflow"},
		{"record with no JSON report", []string{"probe", "--record", "--report", "markdown=" + filepath.Join(dir, "r.md"), w}, "--record writes the responses in the JSON report: give --report json too"},
		{"strict with no baseline", []string{"probe", "--baseline-strict", w}, "--baseline-strict compares the responses with those of --baseline: give --baseline too"},
		{"strict with a baseline that recorded none", []string{"probe", "--baseline-strict", "--baseline", plain, w}, "the baseline records no response; write it with --record"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != probe.ExitConfigError {
				t.Errorf("start(%v) = %d, want %d; stderr: %s", tt.args, code, probe.ExitConfigError, c.errWriter)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}
