package ssh

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/mozership/probe/sdk"
	"golang.org/x/crypto/ssh"
)

const testCode = "123456"

// fakePrompter answers every question with answer, and keeps what it was
// asked.
type fakePrompter struct {
	answer string

	mu    sync.Mutex
	asked []sdk.Question
}

func (p *fakePrompter) Prompt(_ context.Context, q sdk.Question) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, q)
	return p.answer, nil
}

func (p *fakePrompter) questions() []sdk.Question {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sdk.Question(nil), p.asked...)
}

// passwordAndCode asks for the password and a one-time code, as sshd asks
// through PAM with a TOTP module.
func passwordAndCode(c ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
	answers, err := client("", "Two-factor login", []string{"Password: ", "Verification code: "}, []bool{false, false})
	if err != nil {
		return nil, err
	}
	if c.User() != testUser || len(answers) != 2 || answers[0] != testPassword || answers[1] != testCode {
		return nil, errors.New("wrong answers")
	}
	return nil, nil
}

// pamOnly has the server log in through keyboard-interactive alone.
func pamOnly(cfg *ssh.ServerConfig, _ *testServer) {
	cfg.PasswordCallback = nil
	cfg.PublicKeyCallback = nil
	cfg.KeyboardInteractiveCallback = passwordAndCode
}

func TestReqDoKeyboardInteractive(t *testing.T) {
	srv := newTestServerWith(t, pamOnly, echo)
	p := &fakePrompter{answer: testCode}
	r := srv.req("hello")
	r.cb = &Callback{prompter: p}

	result, err := r.Do()
	if err != nil {
		t.Fatalf("Do() error: %v", err)
	}
	if result.Res.Stdout != "hello" {
		t.Errorf("Stdout = %q, want hello", result.Res.Stdout)
	}
	// The password is answered with the password of the step, and only the
	// code is asked, with the instruction of the server before it.
	want := []sdk.Question{{Text: "Two-factor login\nVerification code: "}}
	if got := p.questions(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %+v, want %+v", got, want)
	}
}

func TestReqDoKeyboardInteractiveAfterKey(t *testing.T) {
	srv := newTestServerWith(t, func(cfg *ssh.ServerConfig, s *testServer) {
		cfg.PasswordCallback = nil
		key, err := ssh.NewSignerFromKey(s.clientKey)
		if err != nil {
			t.Fatal(err)
		}
		authorized := key.PublicKey().Marshal()
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() != testUser || string(k.Marshal()) != string(authorized) {
				return nil, errors.New("unknown key")
			}
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
				KeyboardInteractiveCallback: func(c ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					answers, err := client("", "", []string{"Verification code: "}, []bool{true})
					if err != nil {
						return nil, err
					}
					if len(answers) != 1 || answers[0] != testCode {
						return nil, errors.New("wrong code")
					}
					return nil, nil
				},
			}}
		}
	}, echo)
	p := &fakePrompter{answer: testCode}
	r := srv.req("hello")
	r.Password = ""
	r.KeyFile = srv.writeClientKey(t, "")
	r.cb = &Callback{prompter: p}

	result, err := r.Do()
	if err != nil {
		t.Fatalf("Do() error: %v", err)
	}
	if result.Res.Stdout != "hello" {
		t.Errorf("Stdout = %q, want hello", result.Res.Stdout)
	}
	want := []sdk.Question{{Text: "Verification code: ", Echo: true}}
	if got := p.questions(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %+v, want %+v", got, want)
	}
}

func TestReqDoKeyboardInteractiveWithoutPrompter(t *testing.T) {
	srv := newTestServerWith(t, pamOnly, echo)

	_, err := srv.req("hello").Do()
	if !errors.Is(err, sdk.ErrNoPrompter) {
		t.Fatalf("Do() error = %v, want %v", err, sdk.ErrNoPrompter)
	}
	if !strings.Contains(err.Error(), `"Verification code:"`) {
		t.Errorf("the error should name the question, got %v", err)
	}
}

func TestChallengeAsksForThePasswordWithoutOne(t *testing.T) {
	p := &fakePrompter{answer: "typed"}
	answers, err := challenge("", p)("", "", []string{"Password: "}, []bool{false})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(answers, []string{"typed"}) {
		t.Errorf("answers = %v, want [typed]", answers)
	}
}

func TestWithPreamble(t *testing.T) {
	tests := []struct {
		name, instruction, want string
	}{
		{"", "", "Code: "},
		{"", "Enter the code\n", "Enter the code\nCode: "},
		{"Login", "Enter the code", "Login\nEnter the code\nCode: "},
	}
	for _, tt := range tests {
		if got := withPreamble(tt.name, tt.instruction, "Code: "); got != tt.want {
			t.Errorf("withPreamble(%q, %q) = %q, want %q", tt.name, tt.instruction, got, tt.want)
		}
	}
}

func TestAsksForPassword(t *testing.T) {
	tests := map[string]bool{
		"Password: ":                         true,
		"user@host's password: ":             true,
		"Verification code: ":                false,
		"One-time password (OATH) for `u': ": false,
		"OTP password: ":                     false,
		"Token password: ":                   false,
	}
	for q, want := range tests {
		if got := asksForPassword(q); got != want {
			t.Errorf("asksForPassword(%q) = %v, want %v", q, got, want)
		}
	}
}
