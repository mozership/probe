// Package engine loads a workflow and runs it: the model of a workflow, the
// loader that reads it from its files, and the engine that runs its jobs.
package engine

import (
	"io"
	"os"
	"path/filepath"

	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/internal/workflowfile"
	"github.com/mozership/probe/sdk"

	"github.com/go-playground/validator/v10"
	"github.com/goccy/go-yaml"
	"github.com/mozership/probe/internal/dag"
	"github.com/mozership/probe/internal/report"
)

type Probe struct {
	FilePath string
	workflow Workflow
	Config   Config
}

type Config struct {
	// Warn is where what is found as the workflow is loaded, and does not
	// keep it from running, is written; nil for nowhere.
	Warn    io.Writer
	Verbose bool
	// Trace, with Verbose, also shows how each action's process is
	// started, called and stopped, and the records an action logs at trace
	// level, for debugging an action.
	Trace  bool
	Timing bool
	// Mutate, for each step whose test held, changes what the action
	// returned a little at a time and evaluates the test again on each
	// change, to tell what the test lets through. It changes neither what
	// the run sends nor how it ends.
	Mutate bool
	// Output selects how the report is delivered while jobs run.
	Output OutputMode
	// Reports lists the report files written once the run has finished.
	Reports []report.Target
	// Baseline is the report of an earlier run, which the reports compare
	// the response times of the repeated steps to, and the response of
	// each step to the one it recorded; nil for none.
	Baseline *report.Report
	// StrictBaseline ends a run whose responses differ from those the
	// baseline recorded with ExitTestFailed, as a test that failed would.
	StrictBaseline bool
	// Record keeps the response of each step in the JSON report, for a
	// later run to compare with as its baseline. The workflow is run once
	// before, unseen and with no report, so that the places that differ
	// from one run to the next, such as an id made anew, are recorded too
	// and not compared.
	Record bool
	// Guard is what the run allows its actions to do, such as only reading,
	// and only from some hosts. Each step's action is told it, and a step
	// whose action does not keep to it is refused unless it is allowed.
	Guard sdk.Guard
	// Env are environment variables read from files, by name, for the vars
	// of the workflow to read where the environment has none of the name.
	// They are given to the vars alone: Probe reads none of its own
	// settings from them, and the actions do not have them in their
	// environment.
	Env map[string]string
	// Vars are values for the vars of the workflow, by name, given by the
	// person running it. Each is taken as it is, in place of what the
	// workflow writes for the var, and the other vars read it.
	Vars map[string]string
	// Actions are the names of the actions of Probe, which a workflow
	// cannot give to an external action under actions. When it is empty,
	// the names a workflow gives are not checked against them.
	Actions []string
	// Jobs narrows the run to the jobs of these ids or names, with the jobs
	// they need and those that always run after them; all jobs when it is
	// empty.
	Jobs []string
	// NeedsNoCheck are the names of the actions whose steps pass without a
	// test, as those of an action that does nothing that could fail: such
	// a step is there for its echo, or to publish what it is given, and is
	// not counted as untested. A step of any other action that nothing
	// checks is. The engine knows no action by itself: the probe command
	// sets this and Actions for the built-in ones.
	NeedsNoCheck []string
	// ActionRunner runs the action of each step. When it is nil, each runs
	// in a process of its own, as PluginActionRunner runs it.
	ActionRunner ActionRunner
	// Terminal is where the person running the workflow answers what the
	// actions ask, such as the one-time code a server asks for to log in;
	// nil when no one is there, and an action that asks fails.
	Terminal Terminal
}

func New(path string, v bool) *Probe {
	return &Probe{
		FilePath: path,
		Config: Config{
			Warn:    os.Stderr,
			Verbose: v,
			Timing:  false,
			Output:  OutputModeAuto,
		},
	}
}

func (p *Probe) Do() error {
	if err := p.Load(); err != nil {
		return err
	}

	return p.workflow.Start(p.Config)
}

func (p *Probe) ExitStatus() int {
	return p.workflow.exitStatus
}

// DagAscii returns the ASCII art representation of the workflow job dependencies with steps
func (p *Probe) DagAscii() (string, error) {
	if err := p.loadGraph(); err != nil {
		return "", err
	}
	return dag.ASCII{}.Render(p.workflow.Graph()), nil
}

// DagMermaid returns the Mermaid format representation of the workflow job dependencies
func (p *Probe) DagMermaid() (string, error) {
	if err := p.loadGraph(); err != nil {
		return "", err
	}
	return dag.Mermaid{}.Render(p.workflow.Graph()), nil
}

// loadGraph loads the workflow for dag to draw, with only the jobs
// Config.Jobs selects, as a run would run them. Needs in a cycle, which a
// run refuses, are refused, as there is no order to draw them in; a need
// that is no job is drawn as it is written.
func (p *Probe) loadGraph() error {
	if err := p.Load(); err != nil {
		return err
	}
	if err := p.workflow.checkCycle(); err != nil {
		return err
	}
	if len(p.Config.Jobs) == 0 {
		return nil
	}
	jobs, _, err := selectJobs(p.workflow.Jobs, p.Config.Jobs)
	if err != nil {
		return err
	}
	p.workflow.Jobs = jobs
	return nil
}

// Load reads the workflow at FilePath, as a run reads it, and refuses it
// for the first thing that keeps it from running as it is written.
func (p *Probe) Load() error {
	files, err := workflowfile.Paths(p.FilePath)
	if err != nil {
		return NewFileError("load_yaml_files", "failed to locate YAML files", err)
	}
	y, data, err := workflowfile.Read(files, ReadFile)
	if err != nil {
		return NewFileError("read_yaml_files", "failed to read YAML files", err)
	}
	if p.Config.Warn != nil {
		for _, r := range workflowfile.RedefinedJobs(files, data) {
			_, _ = io.WriteString(p.Config.Warn, display.WarnLine(r.String()))
		}
	}

	src, err := NewSource(files, data, y)
	if err != nil {
		return NewConfigurationError("decode_yaml", "failed to decode YAML workflow", err)
	}
	if err := src.problemError(); err != nil {
		return err
	}

	aliases, found, err := p.load(src)
	// A wrong name is told before what load stopped at, as all that
	// follows the names reads the uses they give.
	if len(aliases) > 0 {
		return NewConfigurationError("resolve_alias", "failed to resolve the names of external actions", aliases[0])
	}
	if err != nil {
		return err
	}
	// What keeps a job from running is found now, so that the run is
	// refused before any job starts rather than when the job is reached.
	if len(found) > 0 {
		return problemsError(found)
	}
	return nil
}

// LoadSource loads src, the files of the workflow at path as read, as Load
// would with actions, and returns the workflow with what load returns.
func LoadSource(path string, actions []string, src *Source) (*Workflow, []AliasProblem, []Problem, error) {
	p := New(path, false)
	p.Config.Actions = actions
	aliases, problems, err := p.load(src)
	if err != nil {
		return nil, aliases, problems, err
	}
	return &p.workflow, aliases, problems, nil
}

// load decodes src, the files of the workflow as read, into the workflow.
// It returns what is wrong with the names the workflow's actions give, and
// what keeps its jobs from running as they are written, rather than failing
// on them, so that probe check can tell each one and Load the first. The
// error is for what the load cannot go past, such as a text that does not
// decode; the names found before it are returned with it.
func (p *Probe) load(src *Source) ([]AliasProblem, []Problem, error) {
	v := validator.New()
	if err := src.decode(&p.workflow, yaml.Validator(v), yaml.AllowDuplicateMapKey()); err != nil {
		return nil, nil, NewConfigurationError("decode_yaml", "failed to decode YAML workflow", err)
	}

	files := src.Files
	// Set base path for resolving relative paths in embedded actions
	if len(files) > 0 {
		absPath, err := filepath.Abs(files[0].Name)
		if err == nil {
			p.workflow.basePath = filepath.Dir(absPath)
		}
	}

	// The names the workflow gives to external actions are replaced before
	// anything reads a uses, the defaults included.
	aliases := p.workflow.aliasProblems(p.Config.Actions)
	p.workflow.named = p.workflow.namedActions(aliases)
	aliases = append(aliases, p.workflow.resolveAliases(aliases)...)

	p.setDefaultsToSteps()

	// The order the workflow is refused in is set out in validate.go.
	if err := p.workflow.validateIDs(); err != nil {
		return aliases, nil, err
	}
	found, err := p.workflow.validate()
	if err != nil {
		return aliases, nil, err
	}
	return aliases, found, nil
}

func (p *Probe) setDefaultsToSteps() {
	// The job's defaults come first, as what is set is kept: the
	// workflow's then set only what neither the step nor its job did.
	for i := range p.workflow.Jobs {
		p.workflow.Jobs[i].ApplyDefaults()
		p.workflow.Jobs[i].applyDefaults(p.workflow.Defaults)
	}
}
