package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/gittree"
	"github.com/mozership/probe/internal/workflowfile"
)

const checkUsage = "Usage: probe check [--base <ref>] <workflow-file>...\n"

// runCheck prints what is wrong or weak in a workflow, without running it,
// and with --base where it checks less than it did at that git commit.
// It exits with 2 when it finds an error, and with 0 when it finds only
// warnings or nothing.
func (c *Cmd) runCheck() int {
	if len(c.SubCommandArgs) == 0 {
		c.usageError(checkUsage, "workflow file is required")
		return probe.ExitConfigError
	}

	path := strings.Join(c.SubCommandArgs, ",")
	opts := actions.CheckOptions()
	opts.Manifest = actionref.ReadManifest
	if c.Base != "" {
		dir, err := os.MkdirTemp("", "probe-base-")
		if err != nil {
			return c.fail(err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		base, err := exportBase(context.Background(), path, c.Base, dir)
		if err != nil {
			return c.fail(err)
		}
		if base == nil {
			_, _ = fmt.Fprintf(c.outWriter, "%s has none of the workflow's files, so nothing is compared with it\n", c.Base)
		}
		opts.Base = base
	}

	findings, err := probe.Check(path, opts)
	if err != nil {
		return c.fail(err)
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

// exportBase writes the files of rev, a commit of the git repository that
// holds the workflow at path, under dir, and returns the workflow as it was
// there: the files of path that rev has, at their places under dir. It
// returns nil when rev has none of them, as for a workflow added since.
func exportBase(ctx context.Context, path, rev, dir string) (*probe.CheckBase, error) {
	files := splitList(path)
	if len(files) == 0 {
		return nil, nil
	}
	top, err := gittree.Top(ctx, existingDir(files[0]))
	if err != nil {
		return nil, fmt.Errorf("--base: %w", err)
	}
	if err := gittree.Export(ctx, top, rev, dir); err != nil {
		return nil, fmt.Errorf("--base: %w", err)
	}

	var there []string
	for _, f := range files {
		rel, err := filepath.Rel(top, resolve(f))
		if err != nil || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("--base: %s is not in the git repository at %s", f, top)
		}
		p := filepath.Join(dir, rel)
		if found, err := workflowfile.Paths(p); err == nil && len(found) > 0 {
			there = append(there, p)
		}
	}
	if len(there) == 0 {
		return nil, nil
	}
	return &probe.CheckBase{Path: strings.Join(there, ","), Name: rev}, nil
}

// resolve returns p, a file, a directory or a glob, as an absolute path
// with its links resolved, as the top of a git work tree has them: p
// itself when it exists, as a link to a directory of the repository does.
// What does not exist is kept as it is written, under the closest
// directory that does.
func resolve(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	rest := filepath.Base(abs)
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(dir) == dir {
			return abs
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// existingDir returns the directory p, a file, a directory or a glob, is
// in: p itself when it is a directory, and otherwise the closest directory
// above it that exists.
func existingDir(p string) string {
	dir := resolve(p)
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
