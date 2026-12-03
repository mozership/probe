package display

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeTerminal answers with line, once release is closed when it is not nil.
type fakeTerminal struct {
	line    string
	release chan struct{}
	secret  bool
	// asking is the token of the terminal, shared by the fakes of one.
	asking chan struct{}
}

func (t *fakeTerminal) ReadLine() (string, error) {
	if t.release != nil {
		<-t.release
	}
	return t.line, nil
}

func (t *fakeTerminal) ReadSecret() (string, error) {
	t.secret = true
	return t.ReadLine()
}

func (t *fakeTerminal) Restore()         {}
func (t *fakeTerminal) ForRun() Terminal { return t }

func (t *fakeTerminal) Asking() chan struct{} {
	if t.asking == nil {
		t.asking = make(chan struct{}, 1)
	}
	return t.asking
}

func TestPrinterAsk(t *testing.T) {
	tests := []struct {
		name       string
		echo       bool
		wantSecret bool
		wantErr    string
	}{
		{name: "an answer shown as it is typed", echo: true, wantErr: "Code: "},
		// The newline typed is not echoed, so it is written after it.
		{name: "a secret", wantSecret: true, wantErr: "Code: \n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errOut bytes.Buffer
			p := NewPrinterTo(false, new(bytes.Buffer), &errOut)
			term := &fakeTerminal{line: "123456"}

			answer, err := p.Ask(context.Background(), term, "Code: ", tt.echo)
			if err != nil {
				t.Fatal(err)
			}
			if answer != "123456" {
				t.Errorf("answer = %q, want 123456", answer)
			}
			if term.secret != tt.wantSecret {
				t.Errorf("read as a secret: %v, want %v", term.secret, tt.wantSecret)
			}
			if errOut.String() != tt.wantErr {
				t.Errorf("wrote %q, want %q", errOut.String(), tt.wantErr)
			}
		})
	}
}

func TestPrinterAskGivesUpWithCtx(t *testing.T) {
	var errOut bytes.Buffer
	p := NewPrinterTo(false, new(bytes.Buffer), &errOut)
	release := make(chan struct{})
	asking := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	asked := make(chan error, 1)
	go func() {
		_, err := p.Ask(ctx, &fakeTerminal{line: "late", release: release, asking: asking}, "Code: ", true)
		asked <- err
	}()
	for !strings.Contains(syncString(p, &errOut), "Code: ") {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-asked; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want %v", err, context.Canceled)
	}

	// The next question waits for the read the first left going, so that
	// two do not read the terminal at once.
	next := make(chan string, 1)
	go func() {
		answer, _ := p.Ask(context.Background(), &fakeTerminal{line: "next", asking: asking}, "Code: ", true)
		next <- answer
	}()
	select {
	case <-next:
		t.Fatal("the next question was asked while the first was still read")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if answer := <-next; answer != "next" {
		t.Errorf("answer = %q, want next", answer)
	}
}

func TestPrinterAskGivesUpWhileWaiting(t *testing.T) {
	var errOut bytes.Buffer
	p := NewPrinterTo(false, new(bytes.Buffer), &errOut)
	release := make(chan struct{})
	asking := make(chan struct{}, 1)
	first := make(chan string, 1)
	go func() {
		answer, _ := p.Ask(context.Background(), &fakeTerminal{line: "first", release: release, asking: asking}, "First: ", true)
		first <- answer
	}()
	for !strings.Contains(syncString(p, &errOut), "First: ") {
		time.Sleep(time.Millisecond)
	}

	// A question given up while another is read is neither asked nor read.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	late := &fakeTerminal{line: "late", asking: asking}
	if _, err := p.Ask(ctx, late, "Late: ", false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want %v", err, context.DeadlineExceeded)
	}
	close(release)
	if answer := <-first; answer != "first" {
		t.Errorf("answer = %q, want first", answer)
	}
	if late.secret {
		t.Error("the question given up was read")
	}
	if out := syncString(p, &errOut); strings.Contains(out, "Late: ") {
		t.Errorf("the question given up was asked: %q", out)
	}
}

// syncString returns what was written to b, read under the lock p writes
// it under.
func syncString(p *Printer, b *bytes.Buffer) string {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return b.String()
}

func TestPrinterStartUnlessStopped(t *testing.T) {
	p := NewPrinter(false)
	p.spinner.Writer = new(bytes.Buffer)

	started := false
	p.startUnlessStopped(0, func() { started = true })
	if !started {
		t.Error("the spinner paused for a question was not started again")
	}

	// The run stopped it meanwhile, as once it is over.
	p.StopSpinner()
	started = false
	p.startUnlessStopped(0, func() { started = true })
	if started {
		t.Error("the spinner was started again after the run stopped it")
	}
}

func TestFileTerminalReadLine(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := w.WriteString("123456\r\nrest\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	term := NewTerminal(r)
	for _, want := range []string{"123456", "rest"} {
		got, err := term.ReadLine()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("ReadLine() = %q, want %q", got, want)
		}
	}
}

// A secret asked for once the terminal is restored, as when the run is over,
// is not read, for echo not to be turned off again.
func TestFileTerminalReadSecretAfterRestore(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	if _, err := w.WriteString("123456\n"); err != nil {
		t.Fatal(err)
	}

	term := NewTerminal(r)
	term.Restore()
	if _, err := term.ReadSecret(); !errors.Is(err, errRestored) {
		t.Fatalf("ReadSecret() error = %v, want %v", err, errRestored)
	}
	if got, err := term.ReadLine(); err != nil || got != "123456" {
		t.Errorf("ReadLine() = %q, %v: the secret refused was read", got, err)
	}
}

// A run that restored the terminal refuses its own secrets alone: the next
// run given the same terminal still reads them.
func TestFileTerminalRestoreIsOfARun(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })

	shared := NewTerminal(r)
	first := shared.ForRun()
	first.Restore()
	if _, err := first.ReadSecret(); !errors.Is(err, errRestored) {
		t.Errorf("ReadSecret() of the run over = %v, want %v", err, errRestored)
	}
	// A pipe is no terminal, so the read fails, but not as one refused.
	if _, err := shared.ForRun().ReadSecret(); errors.Is(err, errRestored) {
		t.Errorf("ReadSecret() of the next run = %v, want it read", err)
	}
}

// The runs given the same terminal share its token, whatever printer each
// asks with.
func TestFileTerminalAskingIsShared(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })

	shared := NewTerminal(r)
	first, next := shared.ForRun(), shared.ForRun()
	if first.Asking() != next.Asking() {
		t.Error("two runs of one terminal ask one at a time apart")
	}
}
