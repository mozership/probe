package display

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// fakeTerminal answers with line, once release is closed when it is not nil.
type fakeTerminal struct {
	line    string
	release chan struct{}
	secret  bool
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
	p := NewPrinterTo(false, new(bytes.Buffer), new(bytes.Buffer))
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := p.Ask(ctx, &fakeTerminal{line: "late", release: release}, "Code: ", true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want %v", err, context.Canceled)
	}

	// The next question waits for the read the first left going, so that
	// two do not read the terminal at once.
	next := make(chan string, 1)
	go func() {
		answer, _ := p.Ask(context.Background(), &fakeTerminal{line: "next"}, "Code: ", true)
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
