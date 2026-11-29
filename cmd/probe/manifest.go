package main

import (
	"os"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/suggest"
)

const (
	manifestInitUsage = "Usage: probe manifest init <owner>/<repo>\n"
	manifestUsage     = manifestInitUsage + "       probe manifest <tag> <checksums-file> [action-file]\n"
)

// fileExists reports whether the first of args names a file that exists.
func fileExists(args []string) bool {
	if len(args) == 0 {
		return false
	}
	_, err := os.Stat(args[0])
	return err == nil
}

// runManifest prints the action.yml of a release of an external action,
// from the one of the release before it and the checksums of its
// executables, or, with "init <owner>/<repo>", one to start a new action
// from.
func (c *Cmd) runManifest() int {
	args := c.SubCommandArgs
	// A word close to init, such as ini, may yet be a tag: lint is one.
	// After a tag comes a checksums file, and after init a repository, so
	// init is suggested only when the next argument names no file.
	if len(args) > 0 && args[0] != "init" && suggest.Closest(args[0], []string{"init"}) != "" && !fileExists(args[1:]) {
		c.usageError(manifestUsage, "unknown manifest argument %q; did you mean %q?", args[0], "init")
		return probe.ExitConfigError
	}
	if len(args) > 0 && args[0] == "init" {
		if len(args) != 2 {
			c.usageError(manifestInitUsage, "a repository is required")
			return probe.ExitConfigError
		}
		out, err := actionref.Scaffold(args[1])
		if err != nil {
			c.errorf("%v", err)
			return probe.ExitConfigError
		}
		_, _ = c.outWriter.Write(out)
		return 0
	}
	if len(args) < 2 || len(args) > 3 {
		c.usageError(manifestUsage, "a tag and a checksums file are required")
		return probe.ExitConfigError
	}
	actionFile := actionref.ManifestFile
	if len(args) == 3 {
		actionFile = args[2]
	}

	manifest, err := os.ReadFile(actionFile)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	checksums, err := os.Open(args[1])
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	defer func() { _ = checksums.Close() }()

	out, err := actionref.Release(manifest, args[0], checksums)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	_, _ = c.outWriter.Write(out)
	return 0
}
