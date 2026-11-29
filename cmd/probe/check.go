package main

import (
	"fmt"
	"strings"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/actions"
)

const checkUsage = "Usage: probe check <workflow-file>...\n"

// runCheck prints what is wrong or weak in a workflow, without running it.
// It exits with 2 when it finds an error, and with 0 when it finds only
// warnings or nothing.
func (c *Cmd) runCheck() int {
	if len(c.SubCommandArgs) == 0 {
		c.usageError(checkUsage, "workflow file is required")
		return probe.ExitConfigError
	}

	opts := actions.CheckOptions()
	opts.Manifest = actionref.ReadManifest
	findings, err := probe.Check(strings.Join(c.SubCommandArgs, ","), opts)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}

	errs, warnings := 0, 0
	for _, f := range findings {
		_, _ = fmt.Fprintln(c.outWriter, f.String())
		if f.Severity == probe.SeverityError {
			errs++
		} else {
			warnings++
		}
	}
	if len(findings) == 0 {
		_, _ = fmt.Fprintln(c.outWriter, "No problems found")
		return 0
	}
	_, _ = fmt.Fprintf(c.outWriter, "\n%s, %s\n", plural(errs, "error"), plural(warnings, "warning"))
	if errs > 0 {
		return probe.ExitConfigError
	}
	return 0
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
