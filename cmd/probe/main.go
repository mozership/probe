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
	"github.com/mozership/probe/internal/style"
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

// exportBackground sets PROBE_BACKGROUND to light or dark, as the background
// of the terminal is, for this process and the actions to choose colors that
// can be seen on it. It asks the terminal only when out is one that is
// printed to in color, and keeps the value the process was given.
func exportBackground(out *os.File, light func() bool) {
	if os.Getenv(style.BackgroundEnv) != "" || !isatty.IsTerminal(out.Fd()) || !style.ColoredOn(out) {
		return
	}
	background := "dark"
	if light() {
		background = "light"
	}
	_ = os.Setenv(style.BackgroundEnv, background)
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
	// Mutate is --mutate: what each step's test lets through of changes to
	// its response is shown.
	Mutate bool
	// Record is --record: the responses written in the JSON report, for a
	// later run to compare with by --baseline. BaselineStrict is
	// --baseline-strict: a response that differs from the baseline's fails
	// the run.
	Record         bool
	BaselineStrict bool
	DagMermaid     bool
	// Base is the git commit that check compares the workflow with, as
	// --base gives it.
	Base         string
	FmtCheck     bool
	Output       string
	Report       string
	Baseline     string
	ReadOnly     bool
	AllowHosts   string
	AllowActions string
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
	firstFile string
	ver       string
	rev       string
	inReader  io.Reader
	outWriter io.Writer
	errWriter io.Writer
}

func newCmd() *Cmd {
	info, ok := debug.ReadBuildInfo()
	ver, rev := resolveVersion(version, commit, info, ok)
	return &Cmd{
		ver:       ver,
		rev:       rev,
		inReader:  os.Stdin,
		outWriter: os.Stdout,
		errWriter: os.Stderr,
	}
}

func newBufferCmd() *Cmd {
	c := newCmd()
	c.outWriter = new(bytes.Buffer)
	c.errWriter = new(bytes.Buffer)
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
       probe check [--base <ref>] <workflow-file>...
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
                   Use --base to also warn of where it checks less than it
                   did at a git commit, such as origin/main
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

// printOptions writes the flags that have a description, their
// descriptions lined up after the longest of their names.
func (c *Cmd) printOptions() {
	width := 0
	for _, f := range flagSpecs {
		if f.description != "" {
			width = max(width, len(f.long))
		}
	}
	for _, f := range flagSpecs {
		switch {
		case f.description == "":
		case f.short != "":
			_, _ = fmt.Fprintf(c.errWriter, "  -%s, --%-*s %s\n", f.short, width, f.long, f.description)
		default:
			_, _ = fmt.Fprintf(c.errWriter, "      --%-*s %s\n", width, f.long, f.description)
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

// fail writes err, as errorf does, and returns the exit status of an error
// in how the command is used.
func (c *Cmd) fail(err error) int {
	c.errorf("%v", err)
	return probe.ExitConfigError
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

	case c.Base != "" && c.SubCommand != "check":
		c.usageError(checkUsage, "--base can only be used with the check subcommand")
		return probe.ExitConfigError

	case c.FmtCheck && c.SubCommand != "fmt":
		c.usageError(fmtUsage, "--check can only be used with the fmt subcommand")
		return probe.ExitConfigError

	case c.Mutate && c.SubCommand != "":
		c.usageError(tryHelp, "--mutate can only be used to run a workflow")
		return probe.ExitConfigError

	case c.Record && c.SubCommand != "":
		c.usageError(tryHelp, "--record can only be used to run a workflow")
		return probe.ExitConfigError

	case c.BaselineStrict && c.SubCommand != "":
		c.usageError(tryHelp, "--baseline-strict can only be used to run a workflow")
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
		return c.runProbe()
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

func (c *Cmd) printVersion() {
	_, _ = fmt.Fprintf(c.outWriter, "Probe Version %s (commit: %s)\n", c.ver, c.rev)
}

func (c *Cmd) runBuiltinActions(name string) {
	serve, ok := actions.Lookup(name)
	if !ok {
		c.errorf("not supported plugin: %s", name)
		return
	}

	serve()
}
