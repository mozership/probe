package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/envfile"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/varsfile"
	"github.com/mozership/probe/sdk"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	exportTTY(os.Stdout)
	exportExecutable()
	c := newCmd()
	if c != nil {
		os.Exit(c.start(os.Args))
	}
}

// exportTTY sets PROBE_TTY to 1 when out is a terminal. The actions run in
// processes of their own, which have the environment of this one but not
// its terminal, and the printer of an embedded job reads PROBE_TTY to color
// what it writes, which the run prints, as this process colors its own.
// A process that serves an action, whose standard output is no terminal,
// keeps what it was given.
func exportTTY(out *os.File) {
	if isatty.IsTerminal(out.Fd()) {
		_ = os.Setenv("PROBE_TTY", "1")
	}
}

// exportExecutable sets PROBE_EXECUTABLE to the executable of this process,
// for an action that calls an action of Probe with sdk.Caller to
// start it from: the action's own executable is not probe. It is left as it
// is when the executable cannot be told.
func exportExecutable() {
	if exe, err := os.Executable(); err == nil {
		_ = os.Setenv(sdk.ExecutableEnv, exe)
	}
}

type Cmd struct {
	WorkflowPath   string
	SubCommand     string
	SubCommandArgs []string
	Init           bool
	Lint           bool
	Help           bool
	Version        bool
	Verbose        bool
	Timing         bool
	DagMermaid     bool
	FmtCheck       bool
	Output         string
	Report         string
	Baseline       string
	ReadOnly       bool
	AllowHosts     string
	AllowActions   string
	// Trace is -v given twice, as -vv: it also shows how each action's
	// process is started, called and stopped.
	Trace bool
	// Vars are the --var flags given, each as name=value, in their order.
	Vars []string
	// EnvFiles are the files the --env-file flags name, in their order.
	EnvFiles []string
	// VarsFile is the file --vars-file names, or - for the standard input.
	VarsFile string
	// Jobs are the ids or names of the jobs the --job flags select, in
	// their order.
	Jobs []string
	// guardFlags are the guard's flags given, apart from their values, so
	// that a flag given empty or false wins over its environment variable.
	guardFlags map[string]bool
	// firstFile is the first workflow file given before any --, checked
	// as a possibly mistyped subcommand.
	firstFile  string
	validFlags []string
	ver        string
	rev        string
	inReader   io.Reader
	outWriter  io.Writer
	errWriter  io.Writer
	mocking    bool
}

func newCmd() *Cmd {
	info, ok := debug.ReadBuildInfo()
	ver, rev := resolveVersion(version, commit, info, ok)
	return &Cmd{
		validFlags: []string{"help", "h", "version", "timing", "verbose", "v", "vv", "mermaid", "check", "output", "report", "baseline", "read-only", "allow-host", "allow-action", "var", "vars-file", "env-file", "job"},
		ver:        ver,
		rev:        rev,
		inReader:   os.Stdin,
		outWriter:  os.Stdout,
		errWriter:  os.Stderr,
		mocking:    false,
	}
}

func newBufferCmd() *Cmd {
	c := newCmd()
	c.outWriter = new(bytes.Buffer)
	c.errWriter = new(bytes.Buffer)
	c.mocking = true
	return c
}

func (c *Cmd) usage() {
	logo := `
 __  __  __  __  __
|  ||  ||  ||  || _|
|  ||  /| |||  /|  |
| | |  \| |||  \| _|
|_| |_\_|__||__||__|
`

	desc := `
Probe - A YAML-based workflow automation tool.
https://github.com/mozership/probe (ver: %s, rev: %s)
`

	head := `
Usage: probe [options] <workflow-file>...
       probe gen <openapi-file>
       probe dag [--mermaid] [--job <job>] <workflow-file>...
       probe check <workflow-file>...
       probe fmt [--check] <workflow-file>...
       probe coverage <openapi-file|proto-file> <report-file>
       probe guide [topic]
       probe guide <action> [workflow-file]
       probe skill [install [dir]]
       probe manifest init <owner>/<repo>
       probe manifest <tag> <checksums-file> [action-file]
       probe licenses [package]
       probe serve <serve-file>

Arguments:
  workflow-file    Path to a YAML workflow file, a directory or a glob.
                   Several are merged in their order into one workflow,
                   given apart or with commas: "base.yml override.yml" or
                   "base.yml,override.yml".

Subcommands:
  gen <file>       Generate probe workflow YAML from OpenAPI specification
  dag <file>...    Show job dependency graph as ASCII art (default)
                   Use --mermaid to output in Mermaid format, and --job to
                   show only the jobs a run with it runs
  check <file>...  Find what is wrong or weak in a workflow without running it
  fmt <file>...    Format workflow files in place, and print those it changed
                   A directory is every YAML file under it, and - is the
                   standard input, formatted to the standard output
                   Use --check to change nothing, and exit with 1 when a
                   file is not formatted
  coverage <openapi-file|proto-file> <report-file>
                   Show which operations of an OpenAPI document, or methods of
                   a .proto file, the steps of a run checked, from its
                   --report json file
  guide [topic]    Print a page of the documentation as Markdown
                   Without a topic, list the topics
  guide <action> [workflow-file]
                   Print the description of an external action: ./dir,
                   github.com/<owner>/<repo>[@<commit SHA>], or a name the
                   workflow gives under actions
  skill            Print the skill that teaches coding agents to use Probe
                   install [dir] writes it to dir (.claude/skills/probe)
  manifest init <owner>/<repo>
                   Print an action.yml to start a new external action from,
                   published in that GitHub repository
  manifest <tag> <checksums-file> [action-file]
                   Print the action.yml of a release of an external action:
                   action-file (action.yml) with the tag in runs.url and the
                   digests of checksums-file in runs.checksums
  licenses [package]
                   Print the licenses of the modules that the command package
                   (.) is built from, for its release to carry
  serve <file>     Keep running the workflows of a serve file, on a schedule
                   or again and again, each run a process of probe, until
                   interrupted

Options:`

	blue := color.New(color.FgBlue)
	grey := color.New(color.FgHiBlack)

	_, _ = blue.Fprintln(c.errWriter, strings.TrimLeft(logo, "\n"))
	_, _ = grey.Fprintf(c.errWriter, strings.TrimLeft(desc, "\n"), c.ver, c.rev)
	_, _ = fmt.Fprintln(c.errWriter, head)
	c.printOptions()
}

func (c *Cmd) printOptions() {
	options := []struct {
		short, long, description string
	}{
		{"-h", "--help", "Show command usage"},
		{"", "--version", "Show version information"},
		{"", "--timing", "Show timing (start time, response time)"},
		{"-v", "--verbose", "Show each step's request, response and test; -vv also how actions are run"},
		{"", "--output", "Report output: auto, spinner or stream (env: PROBE_OUTPUT)"},
		{"", "--report", "Write reports: json, junit, markdown, github-summary as format[=path],... (env: PROBE_REPORT)"},
		{"", "--baseline", "Compare the response times to those of a --report json file (env: PROBE_BASELINE)"},
		{"", "--read-only", "Refuse what writes, such as an HTTP POST or an UPDATE (env: PROBE_READ_ONLY)"},
		{"", "--allow-host", "Refuse connecting to hosts but these, as host[:port] or *.domain,... (env: PROBE_ALLOW_HOSTS)"},
		{"", "--allow-action", "Run these actions under --read-only or --allow-host although they do not keep to them (env: PROBE_ALLOW_ACTIONS)"},
		{"", "--var", "Give a var of the workflow as name=value, in place of what it writes; can be repeated"},
		{"", "--vars-file", "Give vars of the workflow as a JSON object read from a file, or from the standard input as -"},
		{"", "--env-file", "Read variables for the vars from files of NAME=value lines, as file,...; can be repeated"},
		{"", "--job", "Run only these jobs, by id or name, as job,..., with the jobs they need and the always jobs after them; can be repeated"},
	}

	for _, opt := range options {
		if opt.short != "" {
			_, _ = fmt.Fprintf(c.errWriter, "  %s, %-14s %s\n", opt.short, opt.long, opt.description)
		} else {
			_, _ = fmt.Fprintf(c.errWriter, "      %-14s %s\n", opt.long, opt.description)
		}
	}
}

// The usages written after an error in how the command is used, each ending
// in a newline. Those of the subcommands are with them.
const (
	tryHelp  = "try --help to know more\n"
	jobUsage = "Usage: probe --job <job> <workflow-file>...\n       probe dag [--mermaid] [--job <job>] <workflow-file>...\n"
)

// errorf writes an error to the error writer, as a line that starts with
// [ERROR].
func (c *Cmd) errorf(format string, a ...any) {
	_, _ = fmt.Fprintf(c.errWriter, "[ERROR] "+format+"\n", a...)
}

// usageError writes an error, as errorf does, and then usage, which tells
// how the command is used.
func (c *Cmd) usageError(usage, format string, a ...any) {
	c.errorf(format, a...)
	_, _ = fmt.Fprint(c.errWriter, usage)
}

func (c *Cmd) start(args []string) int {
	if len(args) >= 3 && args[1] == sdk.BuiltinCmd {
		c.runBuiltinActions(args[2])
		return 0
	}

	// Parse arguments manually to allow options after arguments
	if err := c.parseArgs(args[1:]); err != nil {
		c.usageError(tryHelp, "%v", err)
		return probe.ExitConfigError
	}

	// firstFile is set only when no subcommand is given.
	mistyped := mistypedSubCommand(c.firstFile)

	switch {
	case c.Help:
		c.usage()
		return 1

	case c.Version:
		c.printVersion()
		return 0

	case mistyped != "":
		c.usageError(tryHelp, "unknown command %q; did you mean %q?", c.firstFile, mistyped)
		return probe.ExitConfigError

	case c.FmtCheck && c.SubCommand != "fmt":
		c.usageError(fmtUsage, "--check can only be used with the fmt subcommand")
		return probe.ExitConfigError

	case len(c.Jobs) > 0 && c.SubCommand != "" && c.SubCommand != "dag":
		c.usageError(jobUsage, "--job can only be used to run a workflow or with the dag subcommand")
		return probe.ExitConfigError

	case c.SubCommand != "":
		return c.runSubCommand()

	case c.DagMermaid:
		c.usageError(dagUsage, "--mermaid can only be used with the dag subcommand")
		return probe.ExitConfigError

	case c.WorkflowPath == "":
		c.errorf("workflow is required")
		return probe.ExitConfigError

	default:
		if !c.mocking {
			return c.runProbe()
		}
		return 0
	}
}

func (c *Cmd) runSubCommand() int {
	switch c.SubCommand {
	case "gen":
		return c.runGen()
	case "dag":
		return c.runDag()
	case "check":
		return c.runCheck()
	case "fmt":
		return c.runFmt()
	case "coverage":
		return c.runCoverage()
	case "guide":
		return c.runGuide()
	case "skill":
		return c.runSkill()
	case "manifest":
		return c.runManifest()
	case "licenses":
		return c.runLicenses()
	case "serve":
		return c.runServe()
	default:
		c.errorf("unknown subcommand: %s", c.SubCommand)
		return probe.ExitConfigError
	}
}

func (c *Cmd) runProbe() int {
	p := c.newProbe(c.WorkflowPath)
	p.Config.Trace = c.Trace
	if c.Timing {
		p.Config.Timing = true
	}

	// The flag wins over PROBE_OUTPUT, which in turn wins over auto detection.
	outputMode := c.Output
	if outputMode == "" {
		outputMode = os.Getenv("PROBE_OUTPUT")
	}
	mode, err := probe.ParseOutputMode(outputMode)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Output = mode

	// Likewise the flag wins over PROBE_REPORT.
	spec := c.Report
	if spec == "" {
		spec = os.Getenv("PROBE_REPORT")
	}
	reports, err := report.ParseTargets(spec)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Reports = reports

	// And over PROBE_BASELINE. The file is read before the run, so that a
	// run is not made for reports that cannot be compared.
	baseline := c.Baseline
	if baseline == "" {
		baseline = os.Getenv("PROBE_BASELINE")
	}
	if baseline != "" {
		r, err := report.ReadBaseline(baseline)
		if err != nil {
			c.errorf("--baseline: %v", err)
			return probe.ExitConfigError
		}
		p.Config.Baseline = r
	}

	guard, err := c.guard()
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Guard = guard

	// The files give variables for the vars of the workflow to read, as
	// they read the environment.
	env, err := loadEnvFiles(c.EnvFiles)
	if err != nil {
		c.errorf("--env-file: %v", err)
		return probe.ExitConfigError
	}
	p.Config.Env = env
	vars, err := c.vars()
	if err != nil {
		c.errorf("--vars-file: %v", err)
		return probe.ExitConfigError
	}
	p.Config.Vars = vars

	if err := p.Do(); err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	return p.ExitStatus()
}

// newProbe returns the Probe of the workflow at path, with the built-in
// actions, and the jobs the --job flags select, which writes its warnings to
// the error writer.
func (c *Cmd) newProbe(path string) *probe.Probe {
	p := probe.New(path, c.Verbose)
	actions.Configure(&p.Config)
	p.Config.Warn = c.errWriter
	p.Config.Jobs = c.Jobs
	return p
}

// vars returns the vars the run is given, by name: those of --vars-file,
// and over them those of the --var flags, the one given last of a name.
func (c *Cmd) vars() (map[string]string, error) {
	var vars map[string]string
	if c.VarsFile != "" {
		var err error
		if vars, err = varsfile.Read(c.VarsFile, c.inReader); err != nil {
			return nil, err
		}
	}
	if len(c.Vars) == 0 {
		return vars, nil
	}
	if vars == nil {
		vars = make(map[string]string, len(c.Vars))
	}
	for _, v := range c.Vars {
		// Each was checked as it was parsed.
		name, value, _ := parseVar(v)
		vars[name] = value
	}
	return vars, nil
}

// loadEnvFiles reads the variables the files at paths give, by name, for
// the vars of the workflow to read as they read the environment. Among the
// files, the last to give a variable wins.
//
// They are not set in the environment of this process: Probe's own
// settings, such as the guard of the run, and the environment of the
// actions it runs stay what the person running it set, whatever a file
// says.
func loadEnvFiles(paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	env := map[string]string{}
	for _, path := range paths {
		vars, err := envfile.Read(path)
		if err != nil {
			return nil, err
		}
		for _, v := range vars {
			env[v.Name] = v.Value
		}
	}
	return env, nil
}

// guard returns the guard of the run from the flags, each of which wins over
// its environment variable when it is given, even empty or false:
// PROBE_READ_ONLY, PROBE_ALLOW_HOSTS and PROBE_ALLOW_ACTIONS.
func (c *Cmd) guard() (sdk.Guard, error) {
	readOnly := c.ReadOnly
	if !c.guardFlags["read-only"] {
		v, err := parseBool(os.Getenv("PROBE_READ_ONLY"))
		if err != nil {
			return sdk.Guard{}, fmt.Errorf("PROBE_READ_ONLY %w", err)
		}
		readOnly = v
	}
	hosts := c.AllowHosts
	if !c.guardFlags["allow-host"] {
		hosts = os.Getenv("PROBE_ALLOW_HOSTS")
	}
	allowed := c.AllowActions
	if !c.guardFlags["allow-action"] {
		allowed = os.Getenv("PROBE_ALLOW_ACTIONS")
	}
	return sdk.Guard{
		ReadOnly:     readOnly,
		AllowHosts:   splitList(hosts),
		AllowActions: splitList(allowed),
		Keeps:        actions.Keeps(),
	}, nil
}

func (c *Cmd) printVersion() {
	_, _ = fmt.Fprintf(c.outWriter, "Probe Version %s (commit: %s)\n", c.ver, c.rev)
}

func (c *Cmd) runBuiltinActions(name string) {
	serve, ok := actions.Lookup(name)
	if !ok {
		c.errorf("not supported plugin: %s", name)
		return
	}

	if !c.mocking {
		serve()
	}
}
