package main

import (
	"fmt"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actionref"
)

const guideUsage = "Usage: probe guide [topic]\n       probe guide <action> [workflow-file]\n"

// runGuide prints the topic list, or the page for the topic or the
// external action given, with the workflow file whose names it may be.
func (c *Cmd) runGuide() int {
	if len(c.SubCommandArgs) == 0 {
		_, _ = fmt.Fprint(c.outWriter, probe.GuideIndex())
		return 0
	}
	if len(c.SubCommandArgs) > 2 {
		c.usageError(guideUsage, "guide takes a topic or an action, and a workflow file, not %d arguments", len(c.SubCommandArgs))
		return probe.ExitConfigError
	}

	workflow := ""
	if len(c.SubCommandArgs) == 2 {
		workflow = c.SubCommandArgs[1]
	}
	page, err := probe.GuideAction(c.SubCommandArgs[0], workflow, actionref.ReadDoc)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	_, _ = fmt.Fprint(c.outWriter, page)
	return 0
}
