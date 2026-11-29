package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_skill(t *testing.T) {
	dir := t.TempDir()

	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{"print", []string{"probe", "skill"}, 0, "name: probe", ""},
		{"install into a directory", []string{"probe", "skill", "install", dir}, 0, "Wrote " + dir, ""},
		{"unknown argument", []string{"probe", "skill", "bogus"}, probe.ExitConfigError, "", "unknown skill arguments: bogus"},
		{"mistyped install", []string{"probe", "skill", "instal", dir}, probe.ExitConfigError, "", `unknown skill argument "instal"; did you mean "install"?`},
		{"too many arguments", []string{"probe", "skill", "install", "a", "b"}, probe.ExitConfigError, "", "Usage: probe skill"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}
			if out := fmt.Sprintf("%s", c.outWriter); tt.contains != "" && !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %.200s", tt.contains, out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); tt.errContain != "" && !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}

	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Errorf("install should have written SKILL.md: %v", err)
	}
}
