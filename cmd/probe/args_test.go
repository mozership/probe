package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestLookupFlag(t *testing.T) {
	tests := []struct {
		name string
		want string
		ok   bool
	}{
		{"help", "help", true},
		{"h", "help", true},
		{"verbose", "verbose", true},
		{"v", "verbose", true},
		{"vv", "vv", true},
		{"allow-host", "allow-host", true},
		{"invalid", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		f, ok := lookupFlag(tt.name)
		if ok != tt.ok || f.long != tt.want {
			t.Errorf("lookupFlag(%q) = %q, %v, want %q, %v", tt.name, f.long, ok, tt.want, tt.ok)
		}
	}
}

// Every flag in flagSpecs is one parseArgs takes, by each of its names.
func TestCmd_parseArgs_everyFlag(t *testing.T) {
	values := map[string]string{"output": "auto", "report": "json", "var": "a=b"}
	for _, f := range flagSpecs {
		for _, name := range []string{"--" + f.long, "-" + f.short} {
			if name == "-" || f.long == "vv" && name != "-vv" {
				continue
			}
			args := []string{name}
			if f.takesValue {
				v, ok := values[f.long]
				if !ok {
					v = "x"
				}
				args = append(args, v)
			}
			if err := newBufferCmd().parseArgs(args); err != nil {
				t.Errorf("parseArgs(%q) = %v, want no error", args, err)
			}
		}
	}
}

// -v shows what each step did, and -vv, or -v given twice, how the runner
// ran each action's process as well.
func TestCmd_verboseLevels(t *testing.T) {
	tests := []struct {
		args           []string
		verbose, trace bool
	}{
		{[]string{"probe", "test.yml"}, false, false},
		{[]string{"probe", "-v", "test.yml"}, true, false},
		{[]string{"probe", "--verbose", "test.yml"}, true, false},
		{[]string{"probe", "-vv", "test.yml"}, true, true},
		{[]string{"probe", "-v", "test.yml", "-v"}, true, true},
		{[]string{"probe", "--verbose", "-v", "test.yml"}, true, true},
		{[]string{"probe", "-vv", "-v", "test.yml"}, true, true},
	}
	for _, tt := range tests {
		c := newBufferCmd()
		if err := c.parseArgs(tt.args[1:]); err != nil {
			t.Fatalf("parseArgs(%v) = %v", tt.args[1:], err)
		}
		if c.Verbose != tt.verbose || c.Trace != tt.trace {
			t.Errorf("parseArgs(%v): Verbose, Trace = %v, %v, want %v, %v", tt.args[1:], c.Verbose, c.Trace, tt.verbose, tt.trace)
		}
	}
	// -vv is -v given twice, not a long flag of its own.
	for _, arg := range []string{"--vv", "--vv=false", "-vv=true"} {
		c := newBufferCmd()
		if err := c.parseArgs([]string{arg, "test.yml"}); err == nil || !strings.Contains(err.Error(), "unknown flag: "+arg) {
			t.Errorf("parseArgs(%s) = %v, want an unknown flag", arg, err)
		}
	}
}

func TestCmd_parseArgs_dag(t *testing.T) {
	tests := []struct {
		name             string
		args             []string
		expectSubCommand string
		expectSubArgs    []string
		expectDagMermaid bool
	}{
		{
			name:             "dag with workflow file",
			args:             []string{"dag", "workflow.yml"},
			expectSubCommand: "dag",
			expectSubArgs:    []string{"workflow.yml"},
			expectDagMermaid: false,
		},
		{
			name:             "dag with --mermaid flag before file",
			args:             []string{"dag", "--mermaid", "workflow.yml"},
			expectSubCommand: "dag",
			expectSubArgs:    []string{"workflow.yml"},
			expectDagMermaid: true,
		},
		{
			name:             "dag with --mermaid flag after file",
			args:             []string{"dag", "workflow.yml", "--mermaid"},
			expectSubCommand: "dag",
			expectSubArgs:    []string{"workflow.yml"},
			expectDagMermaid: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			err := c.parseArgs(tt.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c.SubCommand != tt.expectSubCommand {
				t.Errorf("SubCommand = %q, want %q", c.SubCommand, tt.expectSubCommand)
			}
			if len(c.SubCommandArgs) != len(tt.expectSubArgs) {
				t.Errorf("SubCommandArgs = %v, want %v", c.SubCommandArgs, tt.expectSubArgs)
			} else {
				for i, arg := range tt.expectSubArgs {
					if c.SubCommandArgs[i] != arg {
						t.Errorf("SubCommandArgs[%d] = %q, want %q", i, c.SubCommandArgs[i], arg)
					}
				}
			}
			if c.DagMermaid != tt.expectDagMermaid {
				t.Errorf("DagMermaid = %v, want %v", c.DagMermaid, tt.expectDagMermaid)
			}
			if c.WorkflowPath != "" {
				t.Errorf("WorkflowPath = %q, want empty", c.WorkflowPath)
			}
		})
	}
}

// TestCmd_parseArgs_workflowFiles keeps the files given apart: they are
// merged in their order as those given with commas are.
func TestCmd_parseArgs_workflowFiles(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		expect string
	}{
		{"one file", []string{"a.yml"}, "a.yml"},
		{"files with commas", []string{"a.yml,b.yml"}, "a.yml,b.yml"},
		{"files apart", []string{"a.yml", "b.yml"}, "a.yml,b.yml"},
		{"files apart and with commas", []string{"a.yml,b.yml", "c.yml", "d.yml,e.yml"}, "a.yml,b.yml,c.yml,d.yml,e.yml"},
		{"flags between the files", []string{"a.yml", "-v", "b.yml", "--var", "x=y", "c.yml"}, "a.yml,b.yml,c.yml"},
		{"files after --", []string{"-v", "--", "-a.yml", "--b.yml"}, "-a.yml,--b.yml"},
		{"a subcommand's name after --", []string{"--", "check", "a.yml"}, "check,a.yml"},
		{"a file before --", []string{"a.yml", "--", "check"}, "a.yml,check"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if err := c.parseArgs(tt.args); err != nil {
				t.Fatalf("parseArgs(%v) unexpected error: %v", tt.args, err)
			}
			if c.WorkflowPath != tt.expect {
				t.Errorf("WorkflowPath = %q, want %q", c.WorkflowPath, tt.expect)
			}
			if c.SubCommand != "" {
				t.Errorf("SubCommand = %q, want empty", c.SubCommand)
			}
		})
	}
}

func TestCmd_parseArgs_subcommandBeforeEndOfOptions(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"check", "--", "-w.yml"}); err != nil {
		t.Fatalf("parseArgs() unexpected error: %v", err)
	}
	if c.SubCommand != "check" || len(c.SubCommandArgs) != 1 || c.SubCommandArgs[0] != "-w.yml" {
		t.Errorf("SubCommand = %q, SubCommandArgs = %v, want check [-w.yml]", c.SubCommand, c.SubCommandArgs)
	}
}

func TestCmd_parseArgs_gen(t *testing.T) {
	c := newBufferCmd()
	err := c.parseArgs([]string{"gen", "openapi.yml"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.SubCommand != "gen" {
		t.Errorf("SubCommand = %q, want %q", c.SubCommand, "gen")
	}
	if len(c.SubCommandArgs) != 1 || c.SubCommandArgs[0] != "openapi.yml" {
		t.Errorf("SubCommandArgs = %v, want [openapi.yml]", c.SubCommandArgs)
	}
	if c.WorkflowPath != "" {
		t.Errorf("WorkflowPath = %q, want empty", c.WorkflowPath)
	}
}

func TestCmd_InvalidFlags(t *testing.T) {
	args := []string{"probe", "--invalid-flag"}
	cmd := newBufferCmd()
	n := cmd.start(args)
	output := fmt.Sprintf("%s", cmd.errWriter)
	expected := strings.TrimLeft(`
[ERROR] unknown flag: --invalid-flag
try --help to know more
`, "\n")

	if n != probe.ExitConfigError {
		t.Errorf("Cmd.start(%v) should return %d for invalid flags", args, probe.ExitConfigError)
	}

	if expected != output {
		t.Errorf("Expected error message about unknown flag, got: %s", output)
	}
}

func TestCmd_parseArgs_report(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		expectReport string
		expectPath   string
		expectErr    string
	}{
		{
			name:         "value after equals",
			args:         []string{"--report=junit=out/junit.xml", "workflow.yml"},
			expectReport: "junit=out/junit.xml",
			expectPath:   "workflow.yml",
		},
		{
			name:         "value as next argument",
			args:         []string{"workflow.yml", "--report", "json,markdown=summary.md"},
			expectReport: "json,markdown=summary.md",
			expectPath:   "workflow.yml",
		},
		{
			name:      "missing value",
			args:      []string{"workflow.yml", "--report"},
			expectErr: "flag needs an argument: --report",
		},
		{
			name:      "value that is a flag",
			args:      []string{"--report", "--verbose", "workflow.yml"},
			expectErr: "flag needs an argument: --report",
		},
		{
			name:      "unknown format",
			args:      []string{"--report=html", "workflow.yml"},
			expectErr: "unknown report format: html",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			err := c.parseArgs(tt.args)

			if tt.expectErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.expectErr) {
					t.Fatalf("parseArgs(%v) error = %v, want it to contain %q", tt.args, err, tt.expectErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v) unexpected error: %v", tt.args, err)
			}
			if c.Report != tt.expectReport {
				t.Errorf("Report = %q, want %q", c.Report, tt.expectReport)
			}
			if c.WorkflowPath != tt.expectPath {
				t.Errorf("WorkflowPath = %q, want %q", c.WorkflowPath, tt.expectPath)
			}
		})
	}
}

func TestCmd_parseArgs_baseline(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		expectBaseline string
		expectErr      string
	}{
		{
			name:           "value after equals",
			args:           []string{"--baseline=main.json", "workflow.yml"},
			expectBaseline: "main.json",
		},
		{
			name:           "value as next argument",
			args:           []string{"workflow.yml", "--baseline", "main.json"},
			expectBaseline: "main.json",
		},
		{
			name:      "missing value",
			args:      []string{"workflow.yml", "--baseline"},
			expectErr: "flag needs an argument: --baseline",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			err := c.parseArgs(tt.args)

			if tt.expectErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.expectErr) {
					t.Fatalf("parseArgs(%v) error = %v, want it to contain %q", tt.args, err, tt.expectErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v) unexpected error: %v", tt.args, err)
			}
			if c.Baseline != tt.expectBaseline {
				t.Errorf("Baseline = %q, want %q", c.Baseline, tt.expectBaseline)
			}
		})
	}
}

func TestCmd_mistypedSubCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gide"), []byte("jobs: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// errOutput is empty for a name taken for a workflow file, which then
	// fails to load, none of them being one.
	tests := []struct {
		name      string
		args      []string
		errOutput string
	}{
		{"close to a subcommand", []string{"probe", "chek", "w.yml"}, "[ERROR] unknown command \"chek\"; did you mean \"check\"?\ntry --help to know more\n"},
		{"in another case", []string{"probe", "Guide"}, "[ERROR] unknown command \"Guide\"; did you mean \"guide\"?\ntry --help to know more\n"},
		{"after a flag", []string{"probe", "--verbose", "fmtt", "w.yml"}, "[ERROR] unknown command \"fmtt\"; did you mean \"fmt\"?\ntry --help to know more\n"},
		{"a file of that name", []string{"probe", "gide"}, ""},
		{"a path", []string{"probe", "./chek"}, ""},
		{"a YAML file", []string{"probe", "check.yml"}, ""},
		{"after --", []string{"probe", "--", "chek"}, ""},
		{"a --job named as a subcommand", []string{"probe", "--job", "check", "w.yml"}, ""},
		{"after a flag with a value", []string{"probe", "--report", "json", "chek"}, "[ERROR] unknown command \"chek\"; did you mean \"check\"?\ntry --help to know more\n"},
		{"close to no subcommand", []string{"probe", "workflow"}, ""},
	}

	clearRunEnv(t)
	t.Chdir(dir)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != probe.ExitConfigError {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, probe.ExitConfigError)
			}
			errOut := fmt.Sprintf("%s", c.errWriter)
			if tt.errOutput == "" {
				file := tt.args[len(tt.args)-1]
				if !strings.Contains(errOut, "failed to locate YAML files (caused by: "+file+": ") {
					t.Errorf("error output = %q, want %s not loaded as a workflow file", errOut, file)
				}
				return
			}
			if errOut != tt.errOutput {
				t.Errorf("error output = %q, want %q", errOut, tt.errOutput)
			}
		})
	}
}

func TestCmd_readOnlyTakesABoolean(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--read-only=maybe", "w.yml"}); err == nil || !strings.Contains(err.Error(), "must be true or false") {
		t.Errorf("parseArgs(--read-only=maybe) = %v, want an error", err)
	}
}

func TestCmd_flagsNeedAnArgument(t *testing.T) {
	flags := []string{"--output", "--report", "--baseline", "--allow-host", "--allow-action", "--var", "--vars-file", "--env-file", "--job"}
	for _, flag := range flags {
		for _, args := range [][]string{{"w.yml", flag}, {flag, "--verbose", "w.yml"}} {
			c := newBufferCmd()
			want := "flag needs an argument: " + flag
			if err := c.parseArgs(args); err == nil || err.Error() != want {
				t.Errorf("parseArgs(%q) = %v, want %q", args, err, want)
			}
		}
	}
}

func TestCmd_flagsWithoutAValueLeaveTheNextArgument(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--timing", "w.yml", "--read-only", "x.yml"}); err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if c.WorkflowPath != "w.yml,x.yml" || !c.Timing || !c.ReadOnly {
		t.Errorf("parseArgs() = %+v, want w.yml,x.yml with --timing and --read-only", c)
	}
}

func TestCmd_parseArgs_var(t *testing.T) {
	c := newBufferCmd()
	err := c.parseArgs([]string{"--var", "url=http://localhost:8080", "w.yml", "--var=token=a=b", "--var", "empty=", "--var", "url=http://other"})
	if err != nil {
		t.Fatal(err)
	}
	if c.WorkflowPath != "w.yml" {
		t.Errorf("WorkflowPath = %q, want w.yml", c.WorkflowPath)
	}
	want := map[string]string{"url": "http://other", "token": "a=b", "empty": ""}
	if got, err := c.vars(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("vars() = %#v, %v, want %#v", got, err, want)
	}
	if got, err := newBufferCmd().vars(); got != nil || err != nil {
		t.Errorf("vars() = %#v, %v, want nil when no --var is given", got, err)
	}

	for _, args := range [][]string{
		{"--var", "novalue", "w.yml"},
		{"--var", "=value", "w.yml"},
		{"--var= =value", "w.yml"},
		{"w.yml", "--var"},
		{"--var", "--verbose", "w.yml"},
	} {
		if err := newBufferCmd().parseArgs(args); err == nil {
			t.Errorf("parseArgs(%q) = nil, want an error", args)
		}
	}
}

func TestCmd_parseArgs_job(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--job", "tests, Lint", "w.yml", "--job=setup"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"tests", "Lint", "setup"}; !reflect.DeepEqual(c.Jobs, want) {
		t.Errorf("Jobs = %q, want %q", c.Jobs, want)
	}
	for _, args := range [][]string{
		{"w.yml", "--job"},
		{"--job=", "w.yml"},
		{"--job", " , ", "w.yml"},
	} {
		if err := newBufferCmd().parseArgs(args); err == nil {
			t.Errorf("parseArgs(%q) = nil, want --job to need a job", args)
		}
	}
}

func TestCmd_parseArgs_envFile(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--env-file", "a.env, b.env", "w.yml", "--env-file=c.env"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.env", "b.env", "c.env"}; !reflect.DeepEqual(c.EnvFiles, want) {
		t.Errorf("EnvFiles = %q, want %q", c.EnvFiles, want)
	}
	for _, args := range [][]string{
		{"w.yml", "--env-file"},
		{"--env-file=", "w.yml"},
		{"--env-file", " , ", "w.yml"},
	} {
		if err := newBufferCmd().parseArgs(args); err == nil {
			t.Errorf("parseArgs(%q) = nil, want --env-file to need a file", args)
		}
	}
}

// - alone is a value only of --vars-file, the one flag that reads the
// standard input; any other flag is told it needs one.
func TestCmd_dashIsAValueOfVarsFileAlone(t *testing.T) {
	for _, flag := range []string{"--env-file", "--baseline", "--report", "--var", "--job"} {
		err := newBufferCmd().parseArgs([]string{flag, "-", "w.yml"})
		if want := "flag needs an argument: " + flag; err == nil || err.Error() != want {
			t.Errorf("parseArgs(%s -) = %v, want %q", flag, err, want)
		}
	}
}

func TestCmd_parseArgs_varsFile(t *testing.T) {
	c := newBufferCmd()
	if err := c.parseArgs([]string{"--vars-file", "-", "w.yml"}); err != nil {
		t.Fatal(err)
	}
	if c.VarsFile != "-" {
		t.Errorf("VarsFile = %q, want -", c.VarsFile)
	}
	for _, args := range [][]string{
		{"--vars-file=", "w.yml"},
		{"--vars-file", " ", "w.yml"},
		{"--vars-file", "a.json", "--vars-file=b.json", "w.yml"},
	} {
		if err := newBufferCmd().parseArgs(args); err == nil {
			t.Errorf("parseArgs(%q) = nil, want an error", args)
		}
	}
}
