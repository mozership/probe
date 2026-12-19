// Package probe runs and checks Probe workflows from Go, and calls actions
// the way a workflow's steps call them.
package probe

import (
	"os"

	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/check"
	"github.com/mozership/probe/internal/engine"
)

type (
	Probe              = engine.Probe
	Config             = engine.Config
	OutputMode         = engine.OutputMode
	ActionRunner       = engine.ActionRunner
	RunOptions         = engine.RunOptions
	PluginActionRunner = engine.PluginActionRunner
	Terminal           = engine.Terminal
	CheckOptions       = check.CheckOptions
	CheckBase          = check.Base
	Choices            = check.Choices
	Finding            = check.Finding
)

const (
	OutputModeAuto    = engine.OutputModeAuto
	OutputModeSpinner = engine.OutputModeSpinner
	OutputModeStream  = engine.OutputModeStream

	ExitOK          = engine.ExitOK
	ExitTestFailed  = engine.ExitTestFailed
	ExitConfigError = engine.ExitConfigError
	ExitActionError = engine.ExitActionError

	SeverityError   = check.SeverityError
	SeverityWarning = check.SeverityWarning
)

// New returns a Probe that runs the workflow at path, printing step details
// when verbose is set.
func New(path string, verbose bool) *Probe {
	return engine.New(path, verbose)
}

// NewTerminal returns the Terminal of f, which is a terminal, for the
// actions of a run to ask the person running it through, as Config.Terminal.
func NewTerminal(f *os.File) Terminal {
	return engine.NewTerminal(f)
}

// ParseOutputMode reads an output mode as --output takes it.
func ParseOutputMode(s string) (OutputMode, error) {
	return engine.ParseOutputMode(s)
}

// Check reads the workflow at path, a comma-separated list of files, and
// returns what keeps it from running or checking what it seems to.
func Check(path string, opts CheckOptions) ([]Finding, error) {
	return check.Check(path, opts)
}

// BuiltinAction returns the function that serves the built-in action name,
// for a build of Probe that adds actions of its own and hands the other names
// of builtin-actions to these.
func BuiltinAction(name string) (serve func(), ok bool) {
	return actions.Lookup(name)
}
