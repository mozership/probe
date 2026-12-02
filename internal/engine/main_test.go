package engine

import (
	"fmt"
	"os"
	"testing"

	"github.com/mozership/probe/sdk"
)

// TestMain ends at once a run of the test binary as an action, which it
// cannot serve: a test that starts an action without an ActionRunner then
// fails as it starts, rather than once the action is given up on a minute
// later.
func TestMain(m *testing.M) {
	if os.Getenv(sdk.Handshake.MagicCookieKey) == sdk.Handshake.MagicCookieValue {
		fmt.Fprintln(os.Stderr, "the test binary of internal/engine cannot serve an action: give the test an ActionRunner")
		os.Exit(1)
	}
	os.Exit(m.Run())
}
