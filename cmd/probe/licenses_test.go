package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_licenses(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		// The working directory of the test is that of the probe command.
		{"the command of the working directory", []string{"probe", "licenses"}, 0, "The probe executable is built from", ""},
		{"a command given", []string{"probe", "licenses", "."}, 0, "--- NOTICE.txt ---", ""},
		{"a package that is not a command", []string{"probe", "licenses", "../../internal/thirdparty"}, probe.ExitConfigError, "", "not a command"},
		{"too many arguments", []string{"probe", "licenses", ".", "."}, probe.ExitConfigError, "", "Usage: probe licenses"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d: %s", tt.args, code, tt.expectCode, c.errWriter)
			}
			out := fmt.Sprintf("%s", c.outWriter)
			if tt.contains != "" && !strings.Contains(out, tt.contains) {
				t.Errorf("output should contain %q, got: %.200s", tt.contains, out)
			}
			if tt.expectCode != 0 && out != "" {
				t.Errorf("nothing should be printed, got: %.200s", out)
			}
			if errOut := fmt.Sprintf("%s", c.errWriter); !strings.Contains(errOut, tt.errContain) {
				t.Errorf("error output should contain %q, got: %s", tt.errContain, errOut)
			}
		})
	}
}
