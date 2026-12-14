package sdk

import (
	"errors"
	"fmt"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// CheckFailed is the error an action returns when what it checked does not
// hold, such as the consistency action does for a history that could not
// have happened. The runner takes it as a failed check of the step, as it
// takes a test that is false, rather than as an error of the action: it
// tells of the system under test, not of the environment, and the run exits
// with the status of a failed test.
type CheckFailed struct {
	Reason string
}

func (c *CheckFailed) Error() string {
	return c.Reason
}

// FailCheck returns a CheckFailed error with the reason formatted.
func FailCheck(format string, args ...any) error {
	return &CheckFailed{Reason: fmt.Sprintf(format, args...)}
}

// IsCheckFailed reports whether err is, or wraps, a CheckFailed error.
func IsCheckFailed(err error) bool {
	var c *CheckFailed
	return errors.As(err, &c)
}

// checkFailedInfo marks the gRPC status a CheckFailed error is carried in.
var checkFailedInfo = &errdetails.ErrorInfo{Domain: "probe", Reason: "CHECK_FAILED"}

// checkFailedStatus returns the gRPC status that carries err, which is or
// wraps a CheckFailed, to the runner, with the whole of its text as the
// reason, so that what wrapped it is told too.
func checkFailedStatus(err error) error {
	s, detailErr := status.New(codes.FailedPrecondition, err.Error()).WithDetails(checkFailedInfo)
	if detailErr != nil {
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	return s.Err()
}
