package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_check(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	clean := write("clean.yml", "name: clean\njobs:\n- name: J\n  steps:\n  - uses: hello\n    test: res.status == 0\n")
	weak := write("weak.yml", "name: weak\njobs:\n- name: J\n  steps:\n  - uses: shell\n    with:\n      cmd: echo\n")
	broken := write("broken.yml", "name: broken\njobs:\n- name: J\n  steps:\n  - uses: htp\n    test: res.code == 0\n")
	// A workflow split into three files, which only read together have
	// what a workflow needs.
	head := write("head.yml", "name: split\n")
	vars := write("vars.yml", "vars:\n  who: x\n")
	jobs := write("jobs.yml", "jobs:\n- name: J\n  steps:\n  - uses: hello\n    with:\n      name: \"{{vars.who}}\"\n    test: res.status == 0\n")
	notes := write("notes.txt", "name: notes\n")

	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{"a workflow with nothing wrong", []string{"probe", "check", clean}, 0, "No problems found", ""},
		{"a workflow with warnings only", []string{"probe", "check", weak}, 0, "0 errors, 1 warning", ""},
		{"a workflow with an error", []string{"probe", "check", broken}, probe.ExitConfigError, `unknown action "htp"; did you mean "http"?`, ""},
		{"no workflow", []string{"probe", "check"}, probe.ExitConfigError, "", "workflow file is required"},
		{"files given apart", []string{"probe", "check", head, vars, jobs}, 0, "No problems found", ""},
		{"files given apart and with commas", []string{"probe", "check", head + "," + vars, jobs}, 0, "No problems found", ""},
		{"one of the files alone", []string{"probe", "check", head}, probe.ExitConfigError, head + ": error: configuration error in decode_yaml", ""},
		{"files that both have jobs", []string{"probe", "check", weak, clean}, 0, clean + ":2: warning: jobs replaces the jobs of " + weak + ":2, which do not run", ""},
		{"a file named that is not YAML", []string{"probe", "check", clean, notes}, probe.ExitConfigError, "", "notes.txt: not a YAML file"},
		{"a second file that does not exist", []string{"probe", "check", clean, filepath.Join(dir, "none.yml")}, probe.ExitConfigError, "", "none.yml: no such file"},
		{"a workflow that does not exist", []string{"probe", "check", filepath.Join(dir, "none.yml")}, probe.ExitConfigError, "", "no such file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d; stdout: %s; stderr: %s", tt.args, code, tt.expectCode, c.outWriter, c.errWriter)
			}
			if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}

// TestCmd_checkColor tests that the severities and the counts of what was
// found are colored when color is asked for, and that what is written to
// anything but a terminal is not colored otherwise.
func TestCmd_checkColor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.yml")
	// Step 0 has no test, a warning, and step 1 an unknown action, an error.
	both := "name: both\njobs:\n- name: J\n  steps:\n  - uses: shell\n    with:\n      cmd: echo\n  - uses: htp\n    test: res.code == 0\n"
	weak := "name: weak\njobs:\n- name: J\n  steps:\n  - uses: shell\n    with:\n      cmd: echo\n"
	const red, yellow = "\x1b[31;1m", "\x1b[33;1m"

	tests := []struct {
		name     string
		workflow string
		env      map[string]string
		contains []string
	}{
		{"forced", both, map[string]string{"FORCE_COLOR": "1"}, []string{": " + red + "error\x1b[", ": " + yellow + "warning\x1b[", "\n" + red + "1 error\x1b[", ", " + yellow + "1 warning\x1b["}},
		{"a count of none", weak, map[string]string{"FORCE_COLOR": "1"}, []string{"\n0 errors, " + yellow + "1 warning\x1b["}},
		{"not a terminal", both, nil, nil},
		{"a step of a run on a terminal", both, map[string]string{"PROBE_TTY": "1"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{"FORCE_COLOR", "NO_COLOR", "PROBE_TTY", "GITHUB_ACTIONS"} {
				t.Setenv(name, tt.env[name])
			}
			if err := os.WriteFile(path, []byte(tt.workflow), 0o600); err != nil {
				t.Fatal(err)
			}
			c := newBufferCmd()
			c.start([]string{"probe", "check", path})
			out := fmt.Sprintf("%s", c.outWriter)
			for _, want := range tt.contains {
				if !strings.Contains(out, want) {
					t.Errorf("output should contain %q, got: %q", want, out)
				}
			}
			if tt.contains == nil && strings.Contains(out, "\x1b") {
				t.Errorf("output should have no color, got: %q", out)
			}
		})
	}
}

// gitRepo makes a git repository in a directory of its own with a commit of
// files, and returns its directory.
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "first")
	return dir
}

func TestCmd_checkBase(t *testing.T) {
	const committed = "name: shop\njobs:\n- name: J\n  steps:\n  - name: Greet\n    uses: hello\n    test: res.status == 0 && res.status != 1\n"
	dir := gitRepo(t, map[string]string{"e2e/shop.yml": committed})
	shop := filepath.Join(dir, "e2e", "shop.yml")
	if err := os.WriteFile(shop, []byte("name: shop\njobs:\n- name: J\n  steps:\n  - name: Greet\n    uses: hello\n    test: res.status == 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	added := filepath.Join(dir, "e2e", "added.yml")
	if err := os.WriteFile(added, []byte(committed), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.yml")
	if err := os.WriteFile(outside, []byte(committed), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{"a test loosened", []string{"probe", "check", "--base", "HEAD", shop}, 0,
			shop + `:7: warning: job 0 "J", step 0 "Greet": since HEAD, test loosened, no longer checking res.status != 1`, ""},
		{"the flag after the file", []string{"probe", "check", shop, "--base=HEAD"}, 0, "0 errors, 1 warning", ""},
		{"a workflow added since", []string{"probe", "check", "--base", "HEAD", added}, 0, "HEAD has none of the workflow's files, so nothing is compared with it", ""},
		{"a commit that is not there", []string{"probe", "check", "--base", "no-such-branch", shop}, probe.ExitConfigError, "", "no-such-branch is not a commit"},
		{"a workflow out of the repository", []string{"probe", "check", "--base", "HEAD", outside}, probe.ExitConfigError, "", "--base:"},
		{"without check", []string{"probe", "--base", "HEAD", shop}, probe.ExitConfigError, "", "--base can only be used with the check subcommand"},
		{"without a value", []string{"probe", "check", shop, "--base"}, probe.ExitConfigError, "", "flag needs an argument: --base"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d; stdout: %s; stderr: %s", tt.args, code, tt.expectCode, c.outWriter, c.errWriter)
			}
			if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}

func TestCmd_checkBaseOfADirectory(t *testing.T) {
	// The workflow is at the top of the repository, where the directory
	// that holds "." is out of it.
	const committed = "name: w\njobs:\n- name: J\n  steps:\n  - name: Greet\n    uses: hello\n    test: res.status == 0 && res.status != 1\n"
	dir := gitRepo(t, map[string]string{"a.yml": committed})
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(strings.Replace(committed, " && res.status != 1", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	const want = "since HEAD, test loosened, no longer checking res.status != 1"
	// A link to the top of the repository, from outside it.
	link := filepath.Join(t.TempDir(), "flows")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{dir, filepath.Join(dir, "*.yml"), ".", link} {
		t.Run(arg, func(t *testing.T) {
			if arg == "." {
				t.Chdir(dir)
			}
			c := newBufferCmd()
			if code := c.start([]string{"probe", "check", "--base", "HEAD", arg}); code != 0 {
				t.Fatalf("start() = %d; stdout: %s; stderr: %s", code, c.outWriter, c.errWriter)
			}
			if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, want) {
				t.Errorf("output should contain %q, got: %s", want, out)
			}
		})
	}
}

func TestAnnotation(t *testing.T) {
	workspace := t.TempDir()
	file := filepath.Join(workspace, "e2e", "shop.yml")
	tests := []struct {
		name string
		f    probe.Finding
		want string
	}{
		{"a warning on a line", probe.Finding{Severity: probe.SeverityWarning, File: file, Line: 7, Where: `job 0 "J", step 0 "Greet"`, Message: "since origin/main, test removed, which was res.code == 200"},
			`::warning file=e2e/shop.yml,line=7,title=probe check::job 0 "J", step 0 "Greet": since origin/main, test removed, which was res.code == 200`},
		{"an error of a file", probe.Finding{Severity: probe.SeverityError, File: file, Message: "YAML: 100% wrong\nsecond line"},
			"::error file=e2e/shop.yml,title=probe check::YAML: 100%25 wrong%0Asecond line"},
		{"a file out of the workspace", probe.Finding{Severity: probe.SeverityWarning, File: "/elsewhere/a,b:c.yml", Line: 1, Message: "m"},
			"::warning file=/elsewhere/a%2Cb%3Ac.yml,line=1,title=probe check::m"},
		{"no file", probe.Finding{Severity: probe.SeverityWarning, Message: "m"},
			"::warning title=probe check::m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := annotation(tt.f, workspace); got != tt.want {
				t.Errorf("annotation() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCmd_checkAnnotations(t *testing.T) {
	dir := t.TempDir()
	weak := filepath.Join(dir, "weak.yml")
	if err := os.WriteFile(weak, []byte("name: weak\njobs:\n- name: J\n  steps:\n  - uses: shell\n    with:\n      cmd: echo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const want = "::warning file=weak.yml,line=5,title=probe check::"

	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_WORKSPACE", dir)
	c := newBufferCmd()
	if code := c.start([]string{"probe", "check", weak}); code != 0 {
		t.Fatalf("start() = %d; stderr: %s", code, c.errWriter)
	}
	if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, weak+":5: warning:") || !strings.Contains(out, want) {
		t.Errorf("output should hold the finding and its annotation, got: %s", out)
	}

	t.Setenv("GITHUB_ACTIONS", "")
	c = newBufferCmd()
	c.start([]string{"probe", "check", weak})
	if out := fmt.Sprintf("%s", c.outWriter); strings.Contains(out, "::warning") {
		t.Errorf("output off GitHub Actions should hold no annotation, got: %s", out)
	}
}

func TestAnnotation_WorkspaceALink(t *testing.T) {
	// The workspace is a link to the repository, and the file is named
	// through it, from a directory under it.
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "e2e"), 0o700); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(t.TempDir(), "ws")
	if err := os.Symlink(real, workspace); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(workspace, "e2e"))
	f := probe.Finding{Severity: probe.SeverityWarning, File: "shop.yml", Line: 3, Message: "m"}
	if got, want := annotation(f, workspace), "::warning file=e2e/shop.yml,line=3,title=probe check::m"; got != want {
		t.Errorf("annotation() = %q, want %q", got, want)
	}
}

func TestCmd_checkBaseThroughLinks(t *testing.T) {
	const strict = "name: w\njobs:\n- name: J\n  steps:\n  - name: Greet\n    uses: hello\n    test: res.status == 0 && res.status != 1\n"
	relaxed := strings.Replace(strict, " && res.status != 1", "", 1)
	dir := gitRepo(t, map[string]string{"workflow.yml": strict, "relaxed.yml": relaxed, "sub/deep/x.txt": "", "sub/flows.yml": strict})
	const want = "since HEAD, test loosened, no longer checking res.status != 1"

	t.Run("a workflow put in place as a link to another", func(t *testing.T) {
		// The workflow is compared with the earlier version of its own
		// name, not of the file the link leads to.
		w := filepath.Join(dir, "workflow.yml")
		if err := os.Remove(w); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("relaxed.yml", w); err != nil {
			t.Fatal(err)
		}
		c := newBufferCmd()
		c.start([]string{"probe", "check", "--base", "HEAD", w})
		if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, want) {
			t.Errorf("output should contain %q, got: %s; stderr: %s", want, out, c.errWriter)
		}
	})

	t.Run("a link to a directory, and ..", func(t *testing.T) {
		// link/../flows.yml is opened as sub/flows.yml, but a glob or an
		// include reads it as flows.yml: it is refused.
		if err := os.Symlink(filepath.Join("sub", "deep"), filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		for _, arg := range []string{dir + "/link/../flows.yml", dir + "/link/../*.yml", dir + "/link/.."} {
			c := newBufferCmd()
			if code := c.start([]string{"probe", "check", "--base", "HEAD", arg}); code != probe.ExitConfigError {
				t.Errorf("start(%s) = %d, want %d", arg, code, probe.ExitConfigError)
			}
			if errOut, want := fmt.Sprintf("%s", c.errWriter), "goes through a link and then .., which is read in two ways"; !strings.Contains(errOut, want) {
				t.Errorf("error output should contain %q, got: %s", want, errOut)
			}
		}
		// .. out of a working directory given as a link is read one way:
		// the working directory is where its links lead.
		t.Chdir(filepath.Join(dir, "link"))
		t.Setenv("PWD", filepath.Join(dir, "link"))
		c := newBufferCmd()
		if code := c.start([]string{"probe", "check", "--base", "HEAD", "../flows.yml"}); code == probe.ExitConfigError {
			t.Errorf("../flows.yml from a linked working directory is refused: %s", c.errWriter)
		}
		// .. that goes through no link is read one way.
		c = newBufferCmd()
		c.start([]string{"probe", "check", "--base", "HEAD", dir + "/sub/../workflow.yml"})
		if out := fmt.Sprintf("%s", c.outWriter); !strings.Contains(out, want) {
			t.Errorf("output should contain %q, got: %s; stderr: %s", want, out, c.errWriter)
		}
	})
}
