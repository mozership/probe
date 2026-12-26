package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
	"github.com/mozership/probe/sdk"
)

func TestCmd_usage(t *testing.T) {
	c := newBufferCmd()
	c.ver = "test-version"
	c.rev = "test-commit"
	c.usage()
	output := fmt.Sprintf("%s", c.errWriter)

	// Check that output contains expected elements
	expectedElements := []string{
		"Probe - A YAML-based workflow automation tool",
		"https://github.com/mozership/probe",
		"test-version",
		"test-commit",
		"Usage: probe [options] <workflow-file>",
		"Options:",
	}

	for _, element := range expectedElements {
		if !strings.Contains(output, element) {
			t.Errorf("usage() output should contain %q, but it doesn't. Output: %s", element, output)
		}
	}

	// Check ASCII art is present (note: colors may not be in output during testing)
	if !strings.Contains(output, "__  __  __  __  __") {
		t.Errorf("usage() output should contain ASCII art")
	}
}

func TestCmd_start(t *testing.T) {
	help := " __  __  __  __  __\n|  ||  ||  ||  || _|\n|  ||  /| |||  /|  |\n| | |  \\| |||  \\| _|\n|_| |_\\_|__||__||__|\n\nProbe - A YAML-based workflow automation tool.\nhttps://github.com/mozership/probe (ver: dev, rev: unknown)\n\nUsage: probe [options] <workflow-file>...\n       probe gen <openapi-file>\n       probe dag [--mermaid] [--job <job>] <workflow-file>...\n       probe check [--base <ref>] <workflow-file>...\n       probe fmt [--check] <workflow-file>...\n       probe coverage <openapi-file|proto-file> <report-file>\n       probe guide [topic]\n       probe guide <action> [workflow-file]\n       probe skill [install [dir]]\n       probe manifest init <owner>/<repo>\n       probe manifest <tag> <checksums-file> [action-file]\n       probe licenses [package]\n       probe serve <serve-file>\n\nArguments:\n  workflow-file    Path to a YAML workflow file, a directory or a glob.\n                   Several are merged in their order into one workflow,\n                   given apart or with commas: \"base.yml override.yml\" or\n                   \"base.yml,override.yml\".\n\nSubcommands:\n  gen <file>       Generate probe workflow YAML from OpenAPI specification\n  dag <file>...    Show job dependency graph as ASCII art (default)\n                   Use --mermaid to output in Mermaid format, and --job to\n                   show only the jobs a run with it runs\n  check <file>...  Find what is wrong or weak in a workflow without running it\n                   Use --base to also warn of where it checks less than it\n                   did at a git commit, such as origin/main\n  fmt <file>...    Format workflow files in place, and print those it changed\n                   A directory is every YAML file under it, and - is the\n                   standard input, formatted to the standard output\n                   Use --check to change nothing, and exit with 1 when a\n                   file is not formatted\n  coverage <openapi-file|proto-file> <report-file>\n                   Show which operations of an OpenAPI document, or methods of\n                   a .proto file, the steps of a run checked, from its\n                   --report json file\n  guide [topic]    Print a page of the documentation as Markdown\n                   Without a topic, list the topics\n  guide <action> [workflow-file]\n                   Print the description of an external action: ./dir,\n                   github.com/<owner>/<repo>[@<commit SHA>], or a name the\n                   workflow gives under actions\n  skill            Print the skill that teaches coding agents to use Probe\n                   install [dir] writes it to dir (.claude/skills/probe)\n  manifest init <owner>/<repo>\n                   Print an action.yml to start a new external action from,\n                   published in that GitHub repository\n  manifest <tag> <checksums-file> [action-file]\n                   Print the action.yml of a release of an external action:\n                   action-file (action.yml) with the tag in runs.url and the\n                   digests of checksums-file in runs.checksums\n  licenses [package]\n                   Print the licenses of the modules that the command package\n                   (.) is built from, for its release to carry\n  serve <file>     Keep running the workflows of a serve file, on a schedule\n                   or again and again, each run a process of probe, until\n                   interrupted\n\nOptions:\n  -h, --help            Show command usage\n      --version         Show version information\n      --timing          Show timing (start time, response time)\n      --mutate          Change each response a test held for, and show what changes it lets through\n  -v, --verbose         Show each step's request, response and test; -vv also how actions are run\n      --output          Report output: auto, spinner or stream (env: PROBE_OUTPUT)\n      --report          Write reports: json, junit, markdown, github-summary as format[=path],... (env: PROBE_REPORT)\n      --baseline        Compare the response times, and the responses recorded, to those of a --report json file (env: PROBE_BASELINE)\n      --baseline-strict Fail a run whose responses differ from those the --baseline recorded\n      --record          Record each step's response in the --report json file, for a later run to compare with\n      --read-only       Refuse what writes, such as an HTTP POST or an UPDATE (env: PROBE_READ_ONLY)\n      --allow-host      Refuse connecting to hosts but these, as host[:port] or *.domain,... (env: PROBE_ALLOW_HOSTS)\n      --allow-action    Run these actions under --read-only or --allow-host although they do not keep to them (env: PROBE_ALLOW_ACTIONS)\n      --var             Give a var of the workflow as name=value, in place of what it writes; can be repeated\n      --vars-file       Give vars of the workflow as a JSON object read from a file, or from the standard input as -\n      --env-file        Read variables for the vars from files of NAME=value lines, as file,...; can be repeated\n      --job             Run only these jobs, by id or name, as job,..., with the jobs they need and the always jobs after them; can be repeated\n"

	tests := []struct {
		name           string
		args           []string
		expectCode     int
		expectWorkflow string
		expectVerbose  bool
		expectTiming   bool
		expectHelp     bool
		expectOutput   string
	}{
		{
			name:           "help flag",
			args:           []string{"probe", "--help"},
			expectCode:     1,
			expectHelp:     true,
			expectWorkflow: "",
			expectVerbose:  false,
			expectTiming:   false,
			expectOutput:   help,
		},
		{
			name:           "version command",
			args:           []string{"probe", "--version"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "",
			expectVerbose:  false,
			expectTiming:   false,
			expectOutput:   "",
		},
		{
			name:           "no workflow specified",
			args:           []string{"probe"},
			expectCode:     probe.ExitConfigError,
			expectHelp:     false,
			expectWorkflow: "",
			expectVerbose:  false,
			expectTiming:   false,
			expectOutput:   "[ERROR] workflow is required\n",
		},
		{
			name:           "workflow argument",
			args:           []string{"probe", "test.yml"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  false,
			expectTiming:   false,
			expectOutput:   "",
		},
		{
			name:           "verbose flag without workflow",
			args:           []string{"probe", "--verbose"},
			expectCode:     probe.ExitConfigError,
			expectHelp:     false,
			expectWorkflow: "",
			expectVerbose:  true,
			expectTiming:   false,
			expectOutput:   "[ERROR] workflow is required\n",
		},
		{
			name:           "timing flag without workflow",
			args:           []string{"probe", "--timing"},
			expectCode:     probe.ExitConfigError,
			expectHelp:     false,
			expectWorkflow: "",
			expectVerbose:  false,
			expectTiming:   true,
			expectOutput:   "[ERROR] workflow is required\n",
		},
		{
			name:           "multiple flags with workflow argument",
			args:           []string{"probe", "--verbose", "--timing", "test.yml"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   true,
			expectOutput:   "",
		},
		{
			name:           "v shorthand flag with workflow argument",
			args:           []string{"probe", "-v", "test.yml"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   false,
			expectOutput:   "",
		},
		{
			name:           "h shorthand flag",
			args:           []string{"probe", "-h"},
			expectCode:     1,
			expectHelp:     true,
			expectWorkflow: "",
			expectVerbose:  false,
			expectTiming:   false,
			expectOutput:   help,
		},
		{
			name:           "options after argument",
			args:           []string{"probe", "test.yml", "--verbose"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   false,
			expectOutput:   "",
		},
		{
			name:           "options after argument with multiple flags",
			args:           []string{"probe", "test.yml", "--verbose", "--timing"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   true,
			expectOutput:   "",
		},
		{
			name:           "mixed options before and after argument",
			args:           []string{"probe", "--verbose", "test.yml", "--timing"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   true,
			expectOutput:   "",
		},
		{
			name:           "shorthand option after argument",
			args:           []string{"probe", "test.yml", "-v"},
			expectCode:     0,
			expectHelp:     false,
			expectWorkflow: "test.yml",
			expectVerbose:  true,
			expectTiming:   false,
			expectOutput:   "",
		},
	}

	clearRunEnv(t)
	// The step is skipped, so that no action is started.
	t.Chdir(t.TempDir())
	if err := os.WriteFile("test.yml", []byte("name: w\njobs:\n- name: j\n  steps:\n  - uses: hello\n    skipif: \"true\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			code := c.start(tt.args)
			output := fmt.Sprintf("%s", c.errWriter)

			if code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}

			if c.WorkflowPath != tt.expectWorkflow {
				t.Errorf("start(%v).WorkflowPath = %q, want %q", tt.args, c.WorkflowPath, tt.expectWorkflow)
			}

			if c.Verbose != tt.expectVerbose {
				t.Errorf("start(%v).Verbose = %v, want %v", tt.args, c.Verbose, tt.expectVerbose)
			}

			if c.Timing != tt.expectTiming {
				t.Errorf("start(%v).Timing = %v, want %v", tt.args, c.Timing, tt.expectTiming)
			}

			if c.Help != tt.expectHelp {
				t.Errorf("start(%v).Help = %v, want %v", tt.args, c.Help, tt.expectHelp)
			}

			// Check that version and commit are set
			if c.ver != version {
				t.Errorf("start(%v).ver = %q, want %q", tt.args, c.ver, version)
			}

			if c.rev != commit {
				t.Errorf("start(%v).rev = %q, want %q", tt.args, c.rev, commit)
			}

			if output != tt.expectOutput {
				t.Errorf("start(%v) output to %q, want %q", tt.args, output, tt.expectOutput)
			}
		})
	}
}

func TestCmd_startRefusesUnknownBuiltinAction(t *testing.T) {
	c := newBufferCmd()
	if code := c.start([]string{"probe", sdk.BuiltinCmd, "unknown"}); code != 0 {
		t.Errorf("start() = %d, want 0", code)
	}
	if got, want := fmt.Sprintf("%s", c.errWriter), "[ERROR] not supported plugin: unknown\n"; got != want {
		t.Errorf("error output = %q, want %q", got, want)
	}
}

func TestCmd_printVersion(t *testing.T) {
	c := newBufferCmd()
	c.ver = "1.0.0"
	c.rev = "abc123"
	c.printVersion()
	got := fmt.Sprintf("%s", c.outWriter)
	expected := "Probe Version 1.0.0 (commit: abc123)\n"

	if got != expected {
		t.Errorf("printVersion() output = %q, want %q", got, expected)
	}
}

func TestCmd_errorf(t *testing.T) {
	c := newBufferCmd()
	c.errorf("%s: %v", "w.yml", "100%")
	if got, want := fmt.Sprint(c.errWriter), "[ERROR] w.yml: 100%\n"; got != want {
		t.Errorf("errorf() wrote %q, want %q", got, want)
	}
}

func TestCmd_fail(t *testing.T) {
	c := newBufferCmd()
	if got := c.fail(errors.New("100% wrong")); got != probe.ExitConfigError {
		t.Errorf("fail() = %d, want %d", got, probe.ExitConfigError)
	}
	if got, want := fmt.Sprint(c.errWriter), "[ERROR] 100% wrong\n"; got != want {
		t.Errorf("fail() wrote %q, want %q", got, want)
	}
}

func TestCmd_usageError(t *testing.T) {
	c := newBufferCmd()
	c.usageError(manifestUsage, "a tag and a checksums file are required")
	want := "[ERROR] a tag and a checksums file are required\n" +
		"Usage: probe manifest init <owner>/<repo>\n" +
		"       probe manifest <tag> <checksums-file> [action-file]\n"
	if got := fmt.Sprint(c.errWriter); got != want {
		t.Errorf("usageError() wrote %q, want %q", got, want)
	}
}

// TestExportTTY tests that exportTTY sets no PROBE_TTY for an output that is
// no terminal, as that of a process that serves an action, and keeps the one
// the process was given.
func TestExportTTY(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()

	t.Setenv("PROBE_TTY", "")
	if err := os.Unsetenv("PROBE_TTY"); err != nil {
		t.Fatal(err)
	}
	exportTTY(w)
	if v, ok := os.LookupEnv("PROBE_TTY"); ok {
		t.Errorf("PROBE_TTY = %q for a pipe, want it unset", v)
	}

	t.Setenv("PROBE_TTY", "1")
	exportTTY(w)
	if v := os.Getenv("PROBE_TTY"); v != "1" {
		t.Errorf("PROBE_TTY = %q, want the 1 it was given", v)
	}
}

// TestExportBackground tests that the terminal is asked for its background
// only when out is one, and that the value given is kept.
func TestExportBackground(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()

	for _, given := range []string{"", "light"} {
		t.Setenv("PROBE_BACKGROUND", given)
		exportBackground(w, func() bool { t.Error("a pipe was asked for its background"); return false })
		if v := os.Getenv("PROBE_BACKGROUND"); v != given {
			t.Errorf("PROBE_BACKGROUND = %q, want the %q it was", v, given)
		}
	}
}

func TestExportExecutable(t *testing.T) {
	t.Setenv(sdk.ExecutableEnv, "")
	exportExecutable()
	want, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(sdk.ExecutableEnv); got != want {
		t.Errorf("%s = %q, want the executable of the process %q", sdk.ExecutableEnv, got, want)
	}
}

// --job narrows a run, or the graph of dag, to some jobs; it narrows
// nothing else, and says so.
func TestCmd_job(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// The steps are skipped, so that no action is started.
	wf := "name: Jobs\njobs:\n" +
		"- id: setup\n  name: Setup\n  steps:\n  - uses: hello\n    skipif: \"true\"\n" +
		"- name: Tests\n  needs: [setup]\n  steps:\n  - uses: hello\n    skipif: \"true\"\n" +
		"- name: Other job\n  steps:\n  - uses: hello\n    skipif: \"true\"\n"
	if err := os.WriteFile("w.yml", []byte(wf), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("run", func(t *testing.T) {
		c := newBufferCmd()
		if err := c.parseArgs([]string{"--job", "Tests", "--report", "json=r.json", "w.yml"}); err != nil {
			t.Fatal(err)
		}
		if code := c.runProbe(); code != 0 {
			t.Fatalf("runProbe() = %d, want 0; stderr: %s", code, c.errWriter)
		}
		data, err := os.ReadFile("r.json")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"id": "setup"`, `"id": "job_1"`, `"total": 2`} {
			if !strings.Contains(string(data), want) {
				t.Errorf("report should contain %q, got: %s", want, data)
			}
		}
		if strings.Contains(string(data), "Other job") {
			t.Errorf("report should not contain the job not selected, got: %s", data)
		}
	})

	// What a run of every job is refused for, in a job a run of some
	// leaves out, refuses the run of some as well; dag refuses a cycle,
	// which it has no order to draw in.
	t.Run("refused in a job left out", func(t *testing.T) {
		bad := map[string]string{
			"missing.yml": "name: Bad\njobs:\n- id: a\n  name: A\n  steps:\n  - uses: hello\n- id: d\n  name: D\n  needs: [nosuch]\n  steps:\n  - uses: hello\n",
			"cycle.yml":   "name: Bad\njobs:\n- id: a\n  name: A\n  steps:\n  - uses: hello\n- id: b\n  name: B\n  needs: [c]\n  steps:\n  - uses: hello\n- id: c\n  name: C\n  needs: [b]\n  steps:\n  - uses: hello\n",
			"uses.yml":    "name: Bad\njobs:\n- id: a\n  name: A\n  steps:\n  - uses: hello\n- id: b\n  name: B\n  steps:\n  - uses: helo\n",
		}
		want := map[string]string{
			"missing.yml": "job 'd' depends on non-existent job 'nosuch'",
			"cycle.yml":   "circular dependency detected",
			"uses.yml":    `unknown action "helo"`,
		}
		for name, content := range bad {
			if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			c := newBufferCmd()
			if err := c.parseArgs([]string{"--job", "a", name}); err != nil {
				t.Fatal(err)
			}
			if code := c.runProbe(); code != probe.ExitConfigError {
				t.Errorf("%s: runProbe() = %d, want %d", name, code, probe.ExitConfigError)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, want[name]) {
				t.Errorf("%s: error output should contain %q, got: %s", name, want[name], errOut)
			}
		}
		for _, args := range [][]string{{"probe", "dag", "cycle.yml"}, {"probe", "dag", "--job", "a", "cycle.yml"}} {
			c := newBufferCmd()
			if code := c.start(args); code != probe.ExitConfigError {
				t.Errorf("start(%q) = %d, want %d", args, code, probe.ExitConfigError)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, "circular dependency detected: ") {
				t.Errorf("start(%q): error output should tell the cycle, got: %s", args, errOut)
			}
		}
	})

	t.Run("coverage of a run of some jobs", func(t *testing.T) {
		spec := "openapi: 3.0.0\ninfo: {title: t, version: \"1\"}\npaths: {}\n"
		rep := `{"name": "Jobs", "jobs": [{"id": "setup", "name": "Setup", "steps": [{"name": "s", "status": "passed", "contract": {"spec": "openapi.yml"}}]}], "selection": {"jobs": ["setup"], "total": 3}}`
		if err := os.WriteFile("openapi.yml", []byte(spec), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("partial.json", []byte(rep), 0o600); err != nil {
			t.Fatal(err)
		}
		c := newBufferCmd()
		c.start([]string{"probe", "coverage", "openapi.yml", "partial.json"})
		want := "[WARN] 1 of the 3 jobs of the workflow ran, selected with --job: setup; the steps of the others are not counted"
		if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, want) {
			t.Errorf("error output should contain %q, got: %s", want, errOut)
		}
	})

	t.Run("unknown job", func(t *testing.T) {
		c := newBufferCmd()
		if err := c.parseArgs([]string{"--job", "Test", "w.yml"}); err != nil {
			t.Fatal(err)
		}
		if code := c.runProbe(); code != probe.ExitConfigError {
			t.Errorf("runProbe() = %d, want %d", code, probe.ExitConfigError)
		}
		want := `[ERROR] no job has the id or name "Test"; did you mean "Tests"?`
		if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, want) {
			t.Errorf("error output should contain %q, got: %s", want, errOut)
		}
	})

	t.Run("dag", func(t *testing.T) {
		c := newBufferCmd()
		if code := c.start([]string{"probe", "dag", "--job", "setup", "w.yml"}); code != 0 {
			t.Fatalf("start() = %d, want 0; stderr: %s", code, c.errWriter)
		}
		out := fmt.Sprintf("%s", c.outWriter)
		if !strings.Contains(out, "Setup") || strings.Contains(out, "Tests") || strings.Contains(out, "Other job") {
			t.Errorf("output should have the job selected alone, got: %s", out)
		}
	})

	for _, sub := range []string{"check", "fmt"} {
		t.Run(sub, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start([]string{"probe", sub, "--job", "setup", "w.yml"}); code != probe.ExitConfigError {
				t.Errorf("start() = %d, want %d", code, probe.ExitConfigError)
			}
			errOut := fmt.Sprintf("%s", c.errWriter)
			for _, want := range []string{"--job can only be used to run a workflow or with the dag subcommand", "Usage: probe --job <job> <workflow-file>..."} {
				if !strings.Contains(errOut, want) {
					t.Errorf("error output should contain %q, got: %s", want, errOut)
				}
			}
		})
	}
}

// A file of vars that cannot be read stops the run before it starts, with
// the status of a mistake in how Probe was run.
func TestCmd_startRefusesVarsFile(t *testing.T) {
	dir := t.TempDir()
	workflow := filepath.Join(dir, "w.yml")
	if err := os.WriteFile(workflow, []byte("name: w\njobs:\n- name: j\n  steps:\n  - uses: hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newBufferCmd()
	c.inReader = strings.NewReader(`["not", "an", "object"]`)
	if got := c.start([]string{"probe", "--vars-file", "-", workflow}); got != probe.ExitConfigError {
		t.Errorf("start = %d, want %d", got, probe.ExitConfigError)
	}
	if msg := c.errWriter.(*bytes.Buffer).String(); !strings.Contains(msg, "--vars-file: the standard input: a JSON object of vars by name is needed, not a list") {
		t.Errorf("error = %q", msg)
	}
}

// clearRunEnv empties the environment variables that configure reads, so
// that those of the shell do not change a run that a test starts.
func clearRunEnv(t *testing.T) {
	t.Helper()
	for _, env := range []string{"PROBE_OUTPUT", "PROBE_REPORT", "PROBE_BASELINE", "PROBE_READ_ONLY", "PROBE_ALLOW_HOSTS", "PROBE_ALLOW_ACTIONS"} {
		t.Setenv(env, "")
	}
}
