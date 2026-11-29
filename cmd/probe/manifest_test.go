package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_manifest(t *testing.T) {
	dir := t.TempDir()
	sum := strings.Repeat("a", 64)
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	action := write("action.yml", "name: greet\nguard: [read-only]\nruns:\n  using: binary\n  url: https://github.com/example/probe-greet/releases/download/v0.1.0/probe-greet_{os}_{arch}\n")
	local := write("local.yml", "runs:\n  using: binary\n  path: probe-greet\n")
	checksums := write("checksums.txt", sum+"  probe-greet_linux_amd64\n")
	released := "name: greet\nguard: [read-only]\nruns:\n  using: binary\n  url: https://github.com/example/probe-greet/releases/download/v0.2.0/probe-greet_{os}_{arch}\n  checksums:\n    linux_amd64: \"" + sum + "\"\n"

	tests := []struct {
		name       string
		args       []string
		expectCode int
		expectOut  string
		errContain string
	}{
		{"action file given", []string{"probe", "manifest", "v0.2.0", checksums, action}, 0, released, ""},
		{"action.yml of the working directory", []string{"probe", "manifest", "v0.2.0", checksums}, 0, released, ""},
		{"no checksums file", []string{"probe", "manifest", "v0.2.0"}, probe.ExitConfigError, "", "       probe manifest <tag>"},
		{"init without a repository", []string{"probe", "manifest", "init"}, probe.ExitConfigError, "", "Usage: probe manifest init"},
		{"mistyped init", []string{"probe", "manifest", "ini", "example/probe-greet"}, probe.ExitConfigError, "", `unknown manifest argument "ini"; did you mean "init"?`},
		{"tag close to init", []string{"probe", "manifest", "lint", checksums, action}, 0, strings.Replace(released, "v0.2.0", "lint", 1), ""},
		{"tag in capitals", []string{"probe", "manifest", "INIT", checksums, action}, 0, strings.Replace(released, "v0.2.0", "INIT", 1), ""},
		{"init with too many arguments", []string{"probe", "manifest", "init", "example/probe-greet", "more"}, probe.ExitConfigError, "", "Usage: probe manifest init"},
		{"init with a bad repository", []string{"probe", "manifest", "init", "probe-greet"}, probe.ExitConfigError, "", "must be <owner>/<repo>"},
		{"too many arguments", []string{"probe", "manifest", "v0.2.0", checksums, action, "more"}, probe.ExitConfigError, "", "Usage: probe manifest"},
		{"missing checksums file", []string{"probe", "manifest", "v0.2.0", filepath.Join(dir, "none.txt"), action}, probe.ExitConfigError, "", "none.txt"},
		{"missing action file", []string{"probe", "manifest", "v0.2.0", checksums, filepath.Join(dir, "none.yml")}, probe.ExitConfigError, "", "none.yml"},
		{"action that cannot be released", []string{"probe", "manifest", "v0.2.0", checksums, local}, probe.ExitConfigError, "", "runs.url is needed"},
	}

	t.Chdir(dir)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}
			if out := fmt.Sprintf("%s", c.outWriter); out != tt.expectOut {
				t.Errorf("output = %q, want %q", out, tt.expectOut)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}

func TestCmd_manifestInit(t *testing.T) {
	c := newBufferCmd()
	if code := c.start([]string{"probe", "manifest", "init", "example/probe-greet"}); code != 0 {
		t.Fatalf("start() = %d, want 0: %s", code, c.errWriter)
	}
	out := fmt.Sprintf("%s", c.outWriter)
	for _, want := range []string{
		"name: greet\n",
		"# guard: [read-only, allow-host]\n",
		"  url: https://github.com/example/probe-greet/releases/download/v0.0.0/probe-greet_{os}_{arch}\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output should contain %q, got:\n%s", want, out)
		}
	}
}
