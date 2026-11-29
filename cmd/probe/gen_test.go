package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_gen(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   []string
		errContain string
	}{
		{
			name:       "gen with petstore spec",
			args:       []string{"probe", "gen", "../../testdata/petstore.yml"},
			expectCode: 0,
			contains: []string{
				"Pet Store API Tests",
				"id: pets",
				"id: list-pets",
				"uses: http",
			},
		},
		{
			name:       "gen without file argument",
			args:       []string{"probe", "gen"},
			expectCode: probe.ExitConfigError,
			errContain: "OpenAPI spec file is required",
		},
		{
			name:       "gen with two files",
			args:       []string{"probe", "gen", "../../testdata/petstore.yml", "other.yml"},
			expectCode: probe.ExitConfigError,
			errContain: "gen takes one OpenAPI spec file, not 2",
		},
		{
			name:       "gen with nonexistent file",
			args:       []string{"probe", "gen", "nonexistent.yml"},
			expectCode: probe.ExitConfigError,
			errContain: "failed to read OpenAPI spec",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			code := c.start(tt.args)
			if code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d", tt.args, code, tt.expectCode)
			}
			if len(tt.contains) > 0 {
				output := fmt.Sprintf("%s", c.outWriter)
				for _, s := range tt.contains {
					if !strings.Contains(output, s) {
						t.Errorf("output should contain %q, got: %s", s, output)
					}
				}
			}
			if tt.errContain != "" {
				errOutput := fmt.Sprintf("%s", c.errWriter)
				if !strings.Contains(errOutput, tt.errContain) {
					t.Errorf("error output should contain %q, got: %s", tt.errContain, errOutput)
				}
			}
		})
	}
}
