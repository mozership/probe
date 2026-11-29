package main

import (
	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/thirdparty"
)

const licensesUsage = "Usage: probe licenses [package]\n"

// runLicenses prints the licenses of the modules that a command package is
// built from, on every platform it is released for, and of the Go standard
// library. Nothing is printed when a module has no license file.
func (c *Cmd) runLicenses() int {
	if len(c.SubCommandArgs) > 1 {
		c.usageError(licensesUsage, "licenses takes one package, not %d", len(c.SubCommandArgs))
		return probe.ExitConfigError
	}
	pkg := "."
	if len(c.SubCommandArgs) == 1 {
		pkg = c.SubCommandArgs[0]
	}
	name, err := thirdparty.Executable(".", pkg)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	modules, err := thirdparty.Modules(".", pkg, thirdparty.Platforms)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	if err := thirdparty.Write(c.outWriter, name, modules); err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	return 0
}
