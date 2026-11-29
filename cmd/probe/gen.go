package main

import (
	"fmt"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/oas"
)

const genUsage = "Usage: probe gen <openapi-file>\n"

func (c *Cmd) runGen() int {
	if len(c.SubCommandArgs) == 0 {
		c.usageError(genUsage, "OpenAPI spec file is required")
		return probe.ExitConfigError
	}
	if len(c.SubCommandArgs) > 1 {
		c.usageError(genUsage, "gen takes one OpenAPI spec file, not %d", len(c.SubCommandArgs))
		return probe.ExitConfigError
	}

	output, err := oas.Generate(c.SubCommandArgs[0])
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}

	_, _ = fmt.Fprint(c.outWriter, output)
	return 0
}
