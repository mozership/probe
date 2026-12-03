package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/sdk"
)

// TestCmd_runProbe_filesGivenApart runs a workflow split into files given
// apart, each of which has a part of what the run reads.
func TestCmd_runProbe_filesGivenApart(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	write := func(name, content string) {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The steps are skipped, so that no action is started.
	write("head.yml", "name: Split\n")
	write("vars.yml", "vars:\n  who: merged\n")
	write("jobs.yml", "jobs:\n- name: \"Job of {{vars.who}}\"\n  steps:\n  - uses: hello\n    skipif: \"true\"\n")
	write("other.yml", "jobs:\n- name: Other job\n  steps:\n  - uses: hello\n    skipif: \"true\"\n")

	tests := []struct {
		name     string
		args     []string
		contains []string
		absent   string
		warn     string
	}{
		{
			name:     "each file has a part",
			args:     []string{"head.yml", "vars.yml", "--report", "json=r.json", "jobs.yml"},
			contains: []string{`"name": "Split"`, `"name": "Job of merged"`},
		},
		{
			name:     "files that both have jobs",
			args:     []string{"head.yml,vars.yml", "jobs.yml", "other.yml", "--report", "json=r.json"},
			contains: []string{`"name": "Other job"`},
			absent:   "Job of merged",
			warn:     "[WARN] other.yml:1: jobs replaces the jobs of jobs.yml:1, which do not run",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if err := c.parseArgs(tt.args); err != nil {
				t.Fatal(err)
			}
			if code := c.runProbe(); code != 0 {
				t.Fatalf("runProbe() = %d, want 0; stderr: %s", code, c.errWriter)
			}
			data, err := os.ReadFile("r.json")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.contains {
				if !strings.Contains(string(data), want) {
					t.Errorf("report should contain %q, got: %s", want, data)
				}
			}
			if tt.absent != "" && strings.Contains(string(data), tt.absent) {
				t.Errorf("report should not contain %q, got: %s", tt.absent, data)
			}
			errOut := fmt.Sprintf("%s", c.errWriter)
			if tt.warn == "" && errOut != "" {
				t.Errorf("error output should be empty, got: %s", errOut)
			}
			if !strings.Contains(errOut, tt.warn) {
				t.Errorf("error output should contain %q, got: %s", tt.warn, errOut)
			}
		})
	}
}

func TestCmd_runProbe_reportEnv(t *testing.T) {
	t.Setenv("PROBE_REPORT", "pdf")

	c := newBufferCmd()
	c.WorkflowPath = "workflow.yml"
	code := c.runProbe()

	if code != probe.ExitConfigError {
		t.Errorf("runProbe() = %d, want %d for an invalid PROBE_REPORT", code, probe.ExitConfigError)
	}
	errOutput := fmt.Sprintf("%s", c.errWriter)
	if !strings.Contains(errOutput, "unknown report format: pdf") {
		t.Errorf("error output should name the bad format, got: %s", errOutput)
	}
}

func TestCmd_runProbe_baseline(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(broken, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		flag     string
		env      string
		expected string
	}{
		{"missing file from the flag", filepath.Join(dir, "none.json"), "", "--baseline: failed to read report"},
		{"broken file from the environment", "", broken, "--baseline: failed to parse report"},
		{"JSON that is no report", empty, "", "--baseline: " + empty + " is not a report of a run"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PROBE_BASELINE", tt.env)
			c := newBufferCmd()
			c.WorkflowPath = "workflow.yml"
			c.Baseline = tt.flag

			if code := c.runProbe(); code != probe.ExitConfigError {
				t.Errorf("runProbe() = %d, want %d", code, probe.ExitConfigError)
			}
			if errOutput := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOutput, tt.expected) {
				t.Errorf("error output should contain %q, got: %s", tt.expected, errOutput)
			}
		})
	}
}

func TestCmd_guard(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    sdk.Guard
		wantErr string
	}{
		{name: "no guard", args: []string{"w.yml"}},
		{
			name: "flags",
			args: []string{"--read-only", "--allow-host", "api.example.com, *.internal", "--allow-action=shell", "w.yml"},
			want: sdk.Guard{ReadOnly: true, AllowHosts: []string{"api.example.com", "*.internal"}, AllowActions: []string{"shell"}},
		},
		{
			name: "environment variables",
			args: []string{"w.yml"},
			env:  map[string]string{"PROBE_READ_ONLY": "true", "PROBE_ALLOW_HOSTS": "localhost:8080", "PROBE_ALLOW_ACTIONS": "shell,ssh"},
			want: sdk.Guard{ReadOnly: true, AllowHosts: []string{"localhost:8080"}, AllowActions: []string{"shell", "ssh"}},
		},
		{
			name: "flags win over environment variables",
			args: []string{"--allow-host", "a.example.com", "w.yml"},
			env:  map[string]string{"PROBE_ALLOW_HOSTS": "b.example.com", "PROBE_READ_ONLY": "0"},
			want: sdk.Guard{AllowHosts: []string{"a.example.com"}},
		},
		{name: "PROBE_READ_ONLY that is not a boolean", args: []string{"w.yml"}, env: map[string]string{"PROBE_READ_ONLY": "yes"}, wantErr: "PROBE_READ_ONLY must be true or false"},
		{
			name: "flags given false or empty win over environment variables",
			args: []string{"--read-only=false", "--allow-host=", "--allow-action=", "w.yml"},
			env:  map[string]string{"PROBE_READ_ONLY": "true", "PROBE_ALLOW_HOSTS": "a.example.com", "PROBE_ALLOW_ACTIONS": "shell"},
			want: sdk.Guard{},
		},
		{
			name: "--read-only=true",
			args: []string{"--read-only=true", "--allow-action=", "w.yml"},
			env:  map[string]string{"PROBE_ALLOW_ACTIONS": "shell"},
			want: sdk.Guard{ReadOnly: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"PROBE_READ_ONLY", "PROBE_ALLOW_HOSTS", "PROBE_ALLOW_ACTIONS"} {
				t.Setenv(k, tt.env[k])
			}
			c := newBufferCmd()
			if err := c.parseArgs(tt.args); err != nil {
				t.Fatal(err)
			}
			got, err := c.guard()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// The kinds of guard the built-in actions keep to are what they
			// declare.
			if !reflect.DeepEqual(got.Keeps, actions.Keeps()) {
				t.Errorf("Keeps = %v, want %v", got.Keeps, actions.Keeps())
			}
			got.Keeps = nil
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("guard = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// The vars of --vars-file are given with those of --var, which win over
// them, and are read from the standard input for -.
func TestCmd_varsFromVarsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vars.json")
	if err := os.WriteFile(path, []byte(`{"url": "http://file", "id": 7, "skip": null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--vars-file", path, "--var", "url=http://flag", "w.yml"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"url": "http://flag", "id": "7"}
	if got, err := c.vars(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("vars() = %#v, %v, want %#v", got, err, want)
	}

	c = newBufferCmd()
	c.inReader = strings.NewReader(`{"body": {"order": 42}}`)
	if err := c.parseArgs([]string{"--vars-file", "-", "w.yml"}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"body": `{"order":42}`}
	if got, err := c.vars(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("vars() from the standard input = %#v, %v, want %#v", got, err, want)
	}
}

func TestCmd_terminal(t *testing.T) {
	c := newBufferCmd()
	c.inReader = strings.NewReader("123456\n")
	if term := c.terminal(); term != nil {
		t.Errorf("terminal() of input that is not a file = %v, want nil", term)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	c.inReader = r
	if term := c.terminal(); term != nil {
		t.Errorf("terminal() of a pipe = %v, want nil", term)
	}
}

func TestLoadEnvFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	base := write("base.env", "ENVFILE_TEST_A=base\nENVFILE_TEST_B=base\nPROBE_ALLOW_ACTIONS=shell\n")
	local := write("local.env", "ENVFILE_TEST_B=local\n")
	env, err := loadEnvFiles([]string{base, local})
	if err != nil {
		t.Fatal(err)
	}
	// The file read last wins among the files.
	want := map[string]string{"ENVFILE_TEST_A": "base", "ENVFILE_TEST_B": "local", "PROBE_ALLOW_ACTIONS": "shell"}
	if !reflect.DeepEqual(env, want) {
		t.Errorf("loadEnvFiles() = %#v, want %#v", env, want)
	}
	// Nothing is set in the environment of the process, so that a setting
	// of Probe, or what an action runs with, is not what a file says.
	for name := range want {
		if _, set := os.LookupEnv(name); set {
			t.Errorf("%s was set in the environment", name)
		}
	}

	if env, err := loadEnvFiles(nil); err != nil || env != nil {
		t.Errorf("loadEnvFiles(nil) = %v, %v", env, err)
	}
	if _, err := loadEnvFiles([]string{filepath.Join(dir, "missing.env")}); err == nil {
		t.Error("loadEnvFiles() = nil, want an error for a file that does not exist")
	}
	bad := write("bad.env", "not a variable\n")
	if _, err := loadEnvFiles([]string{bad}); err == nil || !strings.Contains(err.Error(), bad+":1: ") {
		t.Errorf("loadEnvFiles() = %v, want the file and the line", err)
	}
}

func TestFlagOrEnv(t *testing.T) {
	t.Setenv("PROBE_TEST_FLAG_OR_ENV", "env")
	if got := flagOrEnv("flag", "PROBE_TEST_FLAG_OR_ENV"); got != "flag" {
		t.Errorf("flagOrEnv of a given flag = %q, want flag", got)
	}
	if got := flagOrEnv("", "PROBE_TEST_FLAG_OR_ENV"); got != "env" {
		t.Errorf("flagOrEnv of an empty flag = %q, want env", got)
	}
}
