package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/check"
	"github.com/mozership/probe/internal/gittree"
	"github.com/mozership/probe/internal/style"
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

	// On GitHub Actions each finding is also an annotation, shown on its
	// line of the pull request's diff.
	annotate := os.Getenv("GITHUB_ACTIONS") == "true"
	workspace := os.Getenv("GITHUB_WORKSPACE")
	paint := severityPainter(colors(c.outWriter))
	errs, warnings := 0, 0
	for _, f := range findings {
		_, _ = fmt.Fprintln(c.outWriter, check.Format(f, func(s string) string { return paint(f.Severity, s) }))
		if annotate {
			_, _ = fmt.Fprintln(c.outWriter, annotation(f, workspace))
		}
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
	// A count of none is left as it is, so that a color says there is one.
	errCount, warnCount := plural(errs, "error"), plural(warnings, "warning")
	if errs > 0 {
		errCount = paint(probe.SeverityError, errCount)
	}
	if warnings > 0 {
		warnCount = paint(probe.SeverityWarning, warnCount)
	}
	_, _ = fmt.Fprintf(c.outWriter, "\n%s, %s\n", errCount, warnCount)
	if errs > 0 {
		return probe.ExitConfigError
	}
	return 0
}

// colors tells whether what is written to out is colored: when FORCE_COLOR
// is 1, and otherwise when out is a terminal, unless NO_COLOR is set or the
// terminal is dumb. PROBE_TTY is not read, as it tells of the terminal of
// the run a probe check may be a step of, and not of out, which the step
// reads.
func colors(out io.Writer) bool {
	if os.Getenv("FORCE_COLOR") == "1" {
		return true
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := out.(*os.File)
	return ok && isatty.IsTerminal(f.Fd())
}

// severityPainter returns what shows s in the color of a severity, bold: red
// for an error and yellow for a warning. It returns s as it is when colored
// is false.
func severityPainter(colored bool) func(severity, s string) string {
	return func(severity, s string) string {
		if !colored {
			return s
		}
		mark := style.Warning
		if severity == probe.SeverityError {
			mark = style.Failure
		}
		c := mark.Color().Add(color.Bold)
		c.EnableColor()
		return c.Sprint(s)
	}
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
		// A path through a link and then .. is read in two ways: a file
		// opened follows the link before .., and a glob, a directory's
		// files and what a workflow includes take .. away first. Which
		// earlier version it is cannot be told for sure.
		if twoWays(f) {
			return nil, fmt.Errorf("--base: %s goes through a link and then .., which is read in two ways; give it with no .. after a link", f)
		}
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
	return &probe.CheckBase{Path: strings.Join(there, ","), Name: rev, Tree: dir, Repository: top}, nil
}

// resolve returns p, a file, a directory or a glob, as an absolute path
// with the links of the directories it is in resolved, as the top of a git
// work tree has them. A directory is followed through its own link too, as
// one to a directory of the repository is; a file is not, as a link put in
// its place would have the earlier version of the file it leads to compared.
// The links of a file's directories are resolved in p as it is written,
// before its .. are taken away, as a link followed by .. leads out of where
// the link is when the file is read. What does
// not exist is kept as it is written, under the closest directory that
// does.
func resolve(p string) string {
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		// The files of a directory are read by joining their names to it,
		// which takes its .. away first, so it is resolved as they are.
		// A relative path is kept relative, as the working directory may be
		// given as a link that Abs would clean.
		if r, err := filepath.EvalSymlinks(filepath.Clean(p)); err == nil {
			return absolute(r)
		}
	}
	rest := ""
	for cur := p; ; {
		dir, name := filepath.Split(cur)
		rest = filepath.Join(name, rest)
		if dir == "" {
			dir = "."
		}
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(absolute(r), rest)
		}
		next := strings.TrimRight(dir, string(filepath.Separator))
		if next == "" || next == cur {
			abs, err := filepath.Abs(p)
			if err != nil {
				return p
			}
			return abs
		}
		cur = next
	}
}

// twoWays reports whether p goes through a link and then .., so that it
// leads to one place as its links are followed and to another with its ..
// taken away first.
func twoWays(p string) bool {
	// Clean keeps a relative path relative, so the .. of the working
	// directory, which is read as it leads, are left as they are.
	if resolve(filepath.Clean(p)) != resolve(p) {
		return true
	}
	// A directory is resolved with its .. taken away first, as its files
	// are joined to it, but opened as its links lead.
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		followed, err := filepath.EvalSymlinks(p)
		return err == nil && absolute(followed) != resolve(p)
	}
	return false
}

// absolute returns r, a path with its links resolved, as an absolute one:
// one relative to the working directory is joined to the working directory
// with its links resolved too, as the directory it names may be reached
// through a link.
func absolute(r string) string {
	if filepath.IsAbs(r) {
		return r
	}
	wd, err := os.Getwd()
	if err != nil {
		return r
	}
	if w, err := filepath.EvalSymlinks(wd); err == nil {
		wd = w
	}
	return filepath.Join(wd, r)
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

// annotation returns f as the workflow command of GitHub Actions that
// annotates its line, its file named from workspace, the top of the
// checked-out repository, as GitHub names it in the diff.
func annotation(f probe.Finding, workspace string) string {
	var props []string
	if f.File != "" {
		file := f.File
		if workspace != "" {
			// The workspace is resolved itself, as a file in it is
			// through it.
			ws, err := filepath.EvalSymlinks(workspace)
			if err != nil {
				ws = resolve(workspace)
			}
			if rel, err := filepath.Rel(ws, resolve(file)); err == nil && filepath.IsLocal(rel) {
				file = rel
			}
		}
		props = append(props, "file="+escapeProperty(filepath.ToSlash(file)))
		if f.Line > 0 {
			props = append(props, fmt.Sprintf("line=%d", f.Line))
		}
	}
	props = append(props, "title="+escapeProperty("probe check"))
	msg := f.Message
	if f.Where != "" {
		msg = f.Where + ": " + msg
	}
	return fmt.Sprintf("::%s %s::%s", f.Severity, strings.Join(props, ","), escapeData(msg))
}

// escapeData escapes s, the message of a workflow command, as GitHub
// Actions reads it.
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// escapeProperty escapes s, a property of a workflow command.
func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
