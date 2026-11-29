package main

import (
	"fmt"
	"strings"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/suggest"
)

const skillUsage = "Usage: probe skill [install [dir]]\n"

// runSkill prints the agent skill, or installs it with "install [dir]".
func (c *Cmd) runSkill() int {
	args := c.SubCommandArgs
	switch {
	case len(args) == 0:
		_, _ = fmt.Fprint(c.outWriter, probe.Skill())
		return 0
	case args[0] == "install" && len(args) <= 2:
		dir := ""
		if len(args) == 2 {
			dir = args[1]
		}
		if c.mocking && dir == "" {
			return 0
		}
		path, err := probe.InstallSkill(dir)
		if err != nil {
			c.errorf("%v", err)
			return probe.ExitConfigError
		}
		_, _ = fmt.Fprintf(c.outWriter, "Wrote %s\n", path)
		return 0
	default:
		if s := suggest.Closest(args[0], []string{"install"}); s != "" && s != args[0] {
			c.usageError(skillUsage, "unknown skill argument %q; did you mean %q?", args[0], s)
			return probe.ExitConfigError
		}
		c.usageError(skillUsage, "unknown skill arguments: %s", strings.Join(args, " "))
		return probe.ExitConfigError
	}
}
