package gittree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo makes a git repository in a directory of its own, with a commit of
// files, and returns its top.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "first")
	return dir
}

func TestExport(t *testing.T) {
	// The files of the commit are written whatever the attributes that
	// git archive reads say, and in full: one that is empty, and one that
	// ends without a newline.
	files := map[string]string{
		".gitattributes":     "e2e/shop.yml export-ignore\ne2e/jobs/* export-subst\n",
		"e2e/shop.yml":       "name: shop\n",
		"e2e/jobs/login.yml": "steps: [] # $Format:%H$\n",
		"e2e/empty.yml":      "",
		"e2e/last.yml":       "name: last",
	}
	dir := repo(t, files)
	// The work tree changes after the commit, and the commit is written.
	if err := os.WriteFile(filepath.Join(dir, "e2e", "shop.yml"), []byte("name: changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	top, err := Top(t.Context(), filepath.Join(dir, "e2e"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if top != want {
		t.Errorf("Top() = %q, want %q", top, want)
	}

	to := t.TempDir()
	if err := Export(t.Context(), top, "HEAD", to); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		got, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != content {
			t.Errorf("%s = %q, want %q", name, got, content)
		}
	}
	if _, err := os.Lstat(filepath.Join(to, "link")); !os.IsNotExist(err) {
		t.Errorf("the link was written: %v", err)
	}
}

func TestExport_Refused(t *testing.T) {
	dir := repo(t, map[string]string{"a.yml": "name: a\n"})
	for _, rev := range []string{"", "--output=/tmp/x", "no-such-branch"} {
		err := Export(t.Context(), dir, rev, t.TempDir())
		if err == nil {
			t.Errorf("Export(%q) = nil, want an error", rev)
			continue
		}
		if rev == "no-such-branch" && !strings.Contains(err.Error(), "is not a commit") {
			t.Errorf("Export(%q) = %v", rev, err)
		}
	}
}

func TestTop_NotARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if _, err := Top(t.Context(), t.TempDir()); err == nil {
		t.Error("Top() = nil error, want one")
	}
}
