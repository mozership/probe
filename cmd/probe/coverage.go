package main

import (
	"fmt"
	"strings"

	"github.com/fatih/color"
	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/oas"
	"github.com/mozership/probe/internal/protocoverage"
)

const coverageUsage = "Usage: probe coverage <openapi-file|proto-file> <report-file>\n"

// runCoverage prints which operations and responses of an OpenAPI
// document, or methods of a .proto file, the steps of a run checked, as its
// JSON report records them.
func (c *Cmd) runCoverage() int {
	if len(c.SubCommandArgs) != 2 {
		c.usageError(coverageUsage, "an OpenAPI spec file or a .proto file, and a report file, are required")
		return probe.ExitConfigError
	}

	r, err := oas.ReadReport(c.SubCommandArgs[1])
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	// The steps of the jobs a run narrowed with --job left out are not in
	// the report, so the coverage is less than that of the workflow.
	if p := r.Partial(); p != "" {
		_, _ = fmt.Fprintln(c.errWriter, color.New(color.FgYellow).Sprintf("[WARN] %s; the steps of the others are not counted", p))
	}
	// A .proto file is the contract of the grpc action, and any other the
	// OpenAPI document of the http action.
	newCoverage := oas.NewCoverage
	if strings.HasSuffix(c.SubCommandArgs[0], ".proto") {
		newCoverage = protocoverage.New
	}
	cov, err := newCoverage(c.SubCommandArgs[0], r)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	if err := cov.Write(c.outWriter); err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	return 0
}
