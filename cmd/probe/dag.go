package main

import (
	"fmt"
	"strings"

	"github.com/mozership/probe"
)

const dagUsage = "Usage: probe dag [--mermaid] [--job <job>] <workflow-file>...\n"

func (c *Cmd) runDag() int {
	if len(c.SubCommandArgs) == 0 {
		c.usageError(dagUsage, "workflow file is required")
		return probe.ExitConfigError
	}

	if c.mocking {
		return 0
	}

	p := c.newProbe(strings.Join(c.SubCommandArgs, ","))
	var graph string
	var err error
	if c.DagMermaid {
		graph, err = p.DagMermaid()
	} else {
		graph, err = p.DagAscii()
	}
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	_, _ = fmt.Fprint(c.outWriter, graph)
	return 0
}
