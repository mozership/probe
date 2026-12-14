package sdk

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestIsCheckFailed(t *testing.T) {
	if !IsCheckFailed(fmt.Errorf("wrapped: %w", FailCheck("a read gave %q", "x"))) {
		t.Error("a wrapped CheckFailed is not one")
	}
	if IsCheckFailed(errors.New("a read gave x")) || IsCheckFailed(nil) || IsCheckFailed(Refuse("no")) {
		t.Error("another error is a CheckFailed")
	}
	if got := FailCheck("a read gave %q", "x").Error(); got != `a read gave "x"` {
		t.Errorf("Error() = %q, want the reason as it is", got)
	}
}

func TestClientRunStepCarriesAFailedCheck(t *testing.T) {
	failing := &MockActions{RunFunc: func(map[string]any) (map[string]any, error) {
		return nil, fmt.Errorf("checking: %w", FailCheck("the history could not have happened"))
	}}
	c := &Client{client: directClient{&Server{Impl: failing}}}
	_, _, err := c.RunStep(context.Background(), Call{With: map[string]any{}})
	var f *CheckFailed
	if !errors.As(err, &f) {
		t.Fatalf("err = %v (%T), want a failed check", err, err)
	}
	if f.Reason != "checking: the history could not have happened" {
		t.Errorf("Reason = %q, want the action's error as it is", f.Reason)
	}
	if IsRefused(err) {
		t.Errorf("a failed check is a refusal: %v", err)
	}
}

func TestStatusOfAFailedCheck(t *testing.T) {
	err := fromRPC(sentByAction(toStatus(FailCheck("no order"))))
	var f *CheckFailed
	if !errors.As(err, &f) || f.Reason != "no order" {
		t.Errorf("a failed check sent and received = %v (%T), want the failed check", err, err)
	}
}
