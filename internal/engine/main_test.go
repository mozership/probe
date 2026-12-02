package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/mozership/probe/sdk"
)

// TestMain ends at once a run of the test binary as an action, which it
// cannot serve: a test that starts an action without an ActionRunner then
// fails as it starts, rather than once the action is given up on a minute
// later. It keeps the binaries goBuild builds in a directory of their own.
func TestMain(m *testing.M) {
	if os.Getenv(sdk.Handshake.MagicCookieKey) == sdk.Handshake.MagicCookieValue {
		fmt.Fprintln(os.Stderr, "the test binary of internal/engine cannot serve an action: give the test an ActionRunner")
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "probe-engine-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	builtDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// built holds the binaries goBuild built, by package, in builtDir, which
// TestMain removes once the tests are over.
var (
	builtMu  sync.Mutex
	built    = map[string]string{}
	builtDir string
)

// goBuild puts at dst a copy of the binary of the package pkg, built once for
// all the tests of the package.
func goBuild(t *testing.T, dst, pkg string) {
	t.Helper()
	builtMu.Lock()
	bin, ok := built[pkg]
	if !ok {
		bin = filepath.Join(builtDir, strconv.Itoa(len(built)))
		if out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput(); err != nil {
			builtMu.Unlock()
			t.Fatalf("go build %s: %v\n%s", pkg, err, out)
		}
		built[pkg] = bin
	}
	builtMu.Unlock()

	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
}
