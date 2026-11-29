package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe"
)

func TestCmd_coverage(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "openapi.yml")
	if err := os.WriteFile(spec, []byte(`openapi: 3.0.3
info: {title: users, version: "1"}
paths:
  /users:
    get:
      responses:
        "200": {description: users}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	proto := filepath.Join(dir, "users.proto")
	if err := os.WriteFile(proto, []byte("syntax = \"proto3\";\npackage users.v1;\nimport \"not/at/hand.proto\";\nservice UserService {\n  rpc GetUser(Req) returns (Res);\n  rpc DeleteUser(Req) returns (Res);\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reportFile := filepath.Join(dir, "probe-report.json")
	if err := os.WriteFile(reportFile, []byte(`{"jobs":[{"steps":[{"index":0,"contract":{"spec":"`+spec+`","operation":"GET /users","response":"200"}},{"index":1,"contract":{"spec":"`+proto+`","operation":"users.v1.UserService/GetUser"}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		args       []string
		expectCode int
		contains   string
		errContain string
	}{
		{
			name:       "coverage of a document by a report",
			args:       []string{"probe", "coverage", spec, reportFile},
			expectCode: 0,
			contains:   "Operations: 1 of 1 checked (100.0%)",
		},
		{
			name:       "coverage without a report",
			args:       []string{"probe", "coverage", spec},
			expectCode: probe.ExitConfigError,
			errContain: "an OpenAPI spec file or a .proto file, and a report file, are required",
		},
		{
			name:       "coverage with a report that cannot be read",
			args:       []string{"probe", "coverage", spec, filepath.Join(dir, "none.json")},
			expectCode: probe.ExitConfigError,
			errContain: "failed to read report",
		},
		{
			name:       "coverage of a .proto file",
			args:       []string{"probe", "coverage", proto, reportFile},
			expectCode: 0,
			contains:   "Operations: 1 of 2 checked (50.0%)",
		},
		{
			name:       "coverage with a document the report did not check",
			args:       []string{"probe", "coverage", "../../testdata/petstore.yml", reportFile},
			expectCode: probe.ExitConfigError,
			errContain: "no step of the report was checked against ../../testdata/petstore.yml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBufferCmd()
			if code := c.start(tt.args); code != tt.expectCode {
				t.Errorf("start(%v) = %d, want %d; stderr: %s", tt.args, code, tt.expectCode, c.errWriter)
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
