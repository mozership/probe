package engine

import (
	"bytes"
	"context"
	"os"

	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/sdk"
)

// Printer writes what a run prints: its report, its errors and warnings,
// and, in verbose mode, what its steps did.
type Printer = display.Printer

// NewPrinter returns a printer that writes to the standard output and
// error. Its output is colored whatever it is written to when FORCE_COLOR or
// PROBE_TTY is 1: the CLI sets PROBE_TTY when its standard output is a
// terminal, for the printer of an embedded job, which runs in the process
// of an action, whose standard output is not the terminal.
func NewPrinter(verbose bool) *Printer {
	return display.NewPrinter(verbose)
}

// OutputMode selects how a workflow run delivers its report.
type OutputMode = display.Mode

// The modes a report can be written in.
const (
	// OutputModeAuto picks spinner on an interactive terminal and stream
	// otherwise.
	OutputModeAuto = display.ModeAuto
	// OutputModeSpinner shows the step each running job is at, redrawn in
	// place, and prints the whole report once every job has finished.
	OutputModeSpinner = display.ModeSpinner
	// OutputModeStream prints each job block as soon as it is final and logs
	// step progress to stderr while jobs are still running.
	OutputModeStream = display.ModeStream
)

// ParseOutputMode converts a user supplied name into an OutputMode.
func ParseOutputMode(s string) (OutputMode, error) {
	return display.ParseMode(s)
}

// newBufferPrinter returns a printer that writes to buffers and shows no
// spinner, for tests.
func newBufferPrinter() *Printer {
	return display.NewPrinterTo(false, new(bytes.Buffer), new(bytes.Buffer))
}

// Terminal is where the person running a workflow answers what its actions
// ask.
type Terminal = display.Terminal

// NewTerminal returns the Terminal of f, which is a terminal, for
// Config.Terminal.
func NewTerminal(f *os.File) Terminal {
	return display.NewTerminal(f)
}

// terminalPrompter asks what an action asks at the terminal of the run.
type terminalPrompter struct {
	printer  *Printer
	terminal Terminal
}

func (p *terminalPrompter) Prompt(ctx context.Context, q sdk.Question) (string, error) {
	return p.printer.Ask(ctx, p.terminal, q.Text, q.Echo)
}
