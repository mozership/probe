package display

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"golang.org/x/term"
)

// Terminal is where the person running a workflow answers what its actions
// ask.
type Terminal interface {
	// ReadLine reads a line, shown as it is typed.
	ReadLine() (string, error)
	// ReadSecret reads a line, not shown as it is typed.
	ReadSecret() (string, error)
	// Restore sets the terminal back as it was before the run, for when it
	// ends while a secret is still read with echo off, and refuses the
	// secrets asked for after it.
	Restore()
	// ForRun returns the terminal for one run, whose Restore refuses the
	// secrets of that run alone.
	ForRun() Terminal
	// Asking holds a token while a question is asked at the terminal, for
	// one at a time in every run given it.
	Asking() chan struct{}
}

// errRestored is what a secret asked for once the run is over is read as.
var errRestored = errors.New("the terminal was set back as the run is over")

// NewTerminal returns the Terminal of f, which is a terminal, as it is now.
func NewTerminal(f *os.File) Terminal {
	state, _ := term.GetState(int(f.Fd()))
	return &fileTerminal{tty: &tty{f: f, state: state, asking: make(chan struct{}, 1)}}
}

// tty is the terminal the runs given the same Terminal share.
type tty struct {
	f     *os.File
	state *term.State
	// mu keeps echo from being turned off once a run restored the terminal.
	mu     sync.Mutex
	asking chan struct{}
	// reader is the run reading a secret with echo off, or nil; guarded by
	// mu. Another run is not to turn echo on under it.
	reader *fileTerminal
}

type fileTerminal struct {
	tty *tty
	// restored is guarded by tty.mu.
	restored bool
}

func (t *fileTerminal) ForRun() Terminal {
	return &fileTerminal{tty: t.tty}
}

func (t *fileTerminal) Asking() chan struct{} {
	return t.tty.asking
}

// ReadLine reads a byte at a time, so that nothing after the line is taken
// from the terminal before the next question.
func (t *fileTerminal) ReadLine() (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := t.tty.f.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return strings.TrimSuffix(string(line), "\r"), nil
			}
			line = append(line, b[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return string(line), nil
			}
			return "", err
		}
	}
}

func (t *fileTerminal) ReadSecret() (string, error) {
	t.tty.mu.Lock()
	if t.restored {
		t.tty.mu.Unlock()
		return "", errRestored
	}
	echoOn, err := echoOff(int(t.tty.f.Fd()))
	if err == nil {
		t.tty.reader = t
	}
	t.tty.mu.Unlock()
	if err != nil {
		return "", err
	}
	line, err := t.ReadLine()
	t.tty.mu.Lock()
	defer t.tty.mu.Unlock()
	t.tty.reader = nil
	if !t.restored {
		_ = echoOn()
	}
	return line, err
}

func (t *fileTerminal) Restore() {
	t.tty.mu.Lock()
	defer t.tty.mu.Unlock()
	t.restored = true
	if r := t.tty.reader; r != nil && r != t {
		return
	}
	if t.tty.state != nil {
		_ = term.Restore(int(t.tty.f.Fd()), t.tty.state)
	}
}

// Ask asks question at t, with the spinner stopped while it waits for the
// answer, and one question at a time however many jobs ask. It gives up
// once ctx is done, also while it waits for another question; the read goes
// on until a line is typed, and the next question waits for it, whichever
// run asks it at t.
func (p *Printer) Ask(ctx context.Context, t Terminal, question string, echo bool) (string, error) {
	asking := t.Asking()
	select {
	case asking <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// Both are ready when ctx was done while another question was read.
	if err := ctx.Err(); err != nil {
		<-asking
		return "", err
	}
	resume := p.pauseSpinner()
	_ = p.write(p.errWriter, question)

	type answer struct {
		text string
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		var a answer
		if echo {
			a.text, a.err = t.ReadLine()
		} else {
			a.text, a.err = t.ReadSecret()
			// The newline typed is not echoed either.
			_ = p.write(p.errWriter, "\n")
		}
		resume()
		<-asking
		ch <- a
	}()

	select {
	case a := <-ch:
		return a.text, a.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// pauseSpinner stops the spinner when it is spinning, and returns what
// starts it again, unless the run stopped it meanwhile, as when it is over
// before an answer to a question given up is typed.
func (p *Printer) pauseSpinner() (resume func()) {
	p.spinMu.Lock()
	defer p.spinMu.Unlock()
	if p.spinner == nil || !p.spinner.Active() {
		return func() {}
	}
	stops := p.stops
	p.spinner.Stop()
	return func() { p.startUnlessStopped(stops, p.spinner.Start) }
}

// startUnlessStopped calls start unless the run stopped the spinner since it
// had stopped it stops times.
func (p *Printer) startUnlessStopped(stops int, start func()) {
	p.spinMu.Lock()
	defer p.spinMu.Unlock()
	if p.stops == stops {
		start()
	}
}
