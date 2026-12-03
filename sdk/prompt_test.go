package sdk

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/go-plugin"
)

// askingAction asks its with question of the runner, and returns the answer.
type askingAction struct{}

func (askingAction) Run(with map[string]any) (map[string]any, error) {
	return nil, errors.New("askingAction runs only as a StepAction")
}

func (askingAction) RunStep(call Call) (map[string]any, map[string]any, error) {
	if call.Prompter == nil {
		return nil, nil, ErrNoPrompter
	}
	q, _ := call.With["question"].(string)
	echo, _ := call.With["echo"].(bool)
	answer, err := call.Prompter.Prompt(context.Background(), Question{Text: q, Echo: echo})
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"answer": answer}, nil, nil
}

type promptFunc func(ctx context.Context, q Question) (string, error)

func (f promptFunc) Prompt(ctx context.Context, q Question) (string, error) {
	return f(ctx, q)
}

// pluginClient returns a Client of impl connected over a real go-plugin
// connection, broker included.
func pluginClient(t *testing.T, impl Action) *Client {
	t.Helper()
	client, _ := plugin.TestPluginGRPCConn(t, false, map[string]plugin.Plugin{"actions": &Plugin{Impl: impl}})
	t.Cleanup(func() { _ = client.Close() })
	raw, err := client.Dispense("actions")
	if err != nil {
		t.Fatal(err)
	}
	return raw.(*Client)
}

func TestClientRunStepServesThePrompter(t *testing.T) {
	c := pluginClient(t, askingAction{})

	var asked Question
	p := promptFunc(func(_ context.Context, q Question) (string, error) {
		asked = q
		return "123456", nil
	})
	result, _, err := c.RunStep(context.Background(), Call{With: map[string]any{"question": "Verification code: ", "echo": true}, Prompter: p})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["answer"] != "123456" {
		t.Errorf("answer = %v, want 123456", result["answer"])
	}
	if asked != (Question{Text: "Verification code: ", Echo: true}) {
		t.Errorf("asked %+v", asked)
	}
}

func TestClientRunStepPassesOnTheErrorOfThePrompter(t *testing.T) {
	c := pluginClient(t, askingAction{})

	p := promptFunc(func(context.Context, Question) (string, error) {
		return "", errors.New("the terminal was closed")
	})
	_, _, err := c.RunStep(context.Background(), Call{With: map[string]any{"question": "Code: "}, Prompter: p})
	if err == nil || err.Error() != "the terminal was closed" {
		t.Errorf("err = %v, want the error of the prompter", err)
	}
}

func TestClientRunStepWithoutAPrompter(t *testing.T) {
	c := pluginClient(t, askingAction{})

	_, _, err := c.RunStep(context.Background(), Call{With: map[string]any{"question": "Code: "}})
	if err == nil || err.Error() != ErrNoPrompter.Error() {
		t.Errorf("err = %v, want %v", err, ErrNoPrompter)
	}
}

func TestClientRunStepGivesUpTheQuestionWhenTheCallEnds(t *testing.T) {
	c := pluginClient(t, askingAction{})

	gaveUp := make(chan error, 1)
	p := promptFunc(func(ctx context.Context, _ Question) (string, error) {
		<-ctx.Done()
		gaveUp <- ctx.Err()
		return "", ctx.Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := c.RunStep(ctx, Call{With: map[string]any{"question": "Code: "}, Prompter: p}); err == nil {
		t.Fatal("RunStep() succeeded after the call timed out")
	}
	select {
	case err := <-gaveUp:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the question ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the question was still asked after the call ended")
	}
}
