package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_dag(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expectCode int
		errContain string
	}{
		{
			name:       "dag without file argument",
			args:       []string{"probe", "dag"},
			expectCode: probe.ExitConfigError,
			errContain: "workflow file is required",
		},
		{
			name:       "mermaid flag without dag subcommand",
			args:       []string{"probe", "--mermaid", "test.yml"},
			expectCode: probe.ExitConfigError,
			errContain: "--mermaid can only be used with the dag subcommand",
		},
		{
			name:       "mermaid flag without dag subcommand and without file",
			args:       []string{"probe", "--mermaid"},
			expectCode: probe.ExitConfigError,
			errContain: "--mermaid can only be used with the dag subcommand",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			code := c.start(tt.args)
			if code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}
			if tt.errContain != "" {
				errOutput := fmt.Sprintf("%s", c.errWriter)
				if !strings.Contains(errOutput, tt.errContain) {
					t.Errorf("error output should contain %q, got: %s", tt.errContain, errOutput)
				}
			}
		})
	}
}

// TestCmd_dagOfFilesGivenApart reads each of the files given apart, which
// a run of them reads in the same way.
func TestCmd_dagOfFilesGivenApart(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	head := write("head.yml", "name: split\n")
	jobs := write("jobs.yml", "jobs:\n- name: First job\n  steps:\n  - uses: hello\n- name: Second job\n  needs: [job-0]\n  steps:\n  - uses: hello\n")
	more := write("more.yml", "vars:\n  who: x\n")

	tests := []struct {
		name string
		args []string
	}{
		{"apart", []string{"probe", "dag", head, jobs, more}},
		{"apart and with commas", []string{"probe", "dag", head + "," + jobs, more}},
		{"mermaid between the files", []string{"probe", "dag", head, "--mermaid", jobs, more}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			c.mocking = false
			if code := c.start(tt.args); code != 0 {
				t.Fatalf("start(%v) = %d, want 0; stderr: %s", tt.args, code, c.errWriter)
			}
			out := fmt.Sprintf("%s", c.outWriter)
			for _, want := range []string{"First job", "Second job"} {
				if !strings.Contains(out, want) {
					t.Errorf("output should contain %q, got: %s", want, out)
				}
			}
			if mermaid := strings.HasPrefix(out, "flowchart"); mermaid != c.DagMermaid {
				t.Errorf("output in Mermaid = %v, want %v: %s", mermaid, c.DagMermaid, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); errOut != "" {
				t.Errorf("error output should be empty, got: %s", errOut)
			}
		})
	}

	t.Run("files that both have jobs", func(t *testing.T) {
		other := write("other.yml", "jobs:\n- name: Other job\n  steps:\n  - uses: hello\n")
		c := newBufferCmd()
		c.mocking = false
		if code := c.start([]string{"probe", "dag", head, jobs, other}); code != 0 {
			t.Fatalf("start() = %d, want 0; stderr: %s", code, c.errWriter)
		}
		want := "[WARN] " + other + ":1: jobs replaces the jobs of " + jobs + ":1, which do not run"
		if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, want) {
			t.Errorf("error output should contain %q, got: %s", want, errOut)
		}
		if out := fmt.Sprintf("%s", c.outWriter); strings.Contains(out, "First job") || !strings.Contains(out, "Other job") {
			t.Errorf("output should have the jobs of other.yml alone, got: %s", out)
		}
	})
}
