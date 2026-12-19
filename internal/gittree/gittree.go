// Package gittree writes out the files a git commit holds, so that a
// workflow can be read as it was at that commit, with the files it
// includes.
package gittree

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Top returns the top of the work tree of the git repository that holds
// dir, with its links resolved.
func Top(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(string(out)))
}

// Export writes the files of the tree of rev, a commit of the repository
// whose work tree's top is top, under to, which is to exist. The files are
// written as the commit holds them: the attributes that change what git
// archive writes, such as export-ignore, are not read. Only regular files
// are written, in their directories: a link, which may point out of to,
// and a submodule are left out.
func Export(ctx context.Context, top, rev, to string) error {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("%q is not a git revision", rev)
	}
	tree, err := git(ctx, top, "rev-parse", "--verify", "--quiet", rev+"^{tree}")
	if err != nil {
		return fmt.Errorf("%s is not a commit of the repository at %s", rev, top)
	}
	list, err := git(ctx, top, "ls-tree", "-r", "-z", "--full-tree", strings.TrimSpace(string(tree)))
	if err != nil {
		return err
	}
	files := blobs(list)
	if len(files) == 0 {
		return nil
	}

	root, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	var ids bytes.Buffer
	for _, f := range files {
		ids.WriteString(f.id + "\n")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", top, "cat-file", "--batch")
	cmd.Stdin = &ids
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	writeErr := writeBlobs(bufio.NewReader(out), root, files)
	// The rest is read, so that git is not left writing to a pipe that
	// nothing reads.
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("git cat-file: %s", msg)
		}
		return fmt.Errorf("git cat-file: %w", err)
	}
	return writeErr
}

// blob is a regular file of a tree: its object and where it is.
type blob struct {
	id, name string
	perm     os.FileMode
}

// blobs returns the regular files that list, what git ls-tree -r -z
// prints, names. A name that is not local to the tree is left out.
func blobs(list []byte) []blob {
	var out []blob
	for entry := range bytes.SplitSeq(list, []byte{0}) {
		meta, name, ok := strings.Cut(string(entry), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 || fields[1] != "blob" {
			continue
		}
		var perm os.FileMode
		switch fields[0] {
		case "100644":
			perm = 0o644
		case "100755":
			perm = 0o755
		default:
			// A link is 120000.
			continue
		}
		if name = path.Clean(name); !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		out = append(out, blob{id: fields[2], name: name, perm: perm})
	}
	return out
}

// writeBlobs writes files under root from r, what git cat-file --batch
// prints for their objects, in their order.
func writeBlobs(r *bufio.Reader, root *os.Root, files []blob) error {
	for _, f := range files {
		header, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != f.id || fields[1] != "blob" {
			return fmt.Errorf("git cat-file: %s: unexpected %q", f.name, strings.TrimSpace(header))
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			return fmt.Errorf("git cat-file: %s: %w", f.name, err)
		}
		if dir := path.Dir(f.name); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := writeFile(root, f.name, io.LimitReader(r, size), f.perm); err != nil {
			return err
		}
		// Each object is followed by a newline.
		if _, err := r.Discard(1); err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
	}
	return nil
}

func writeFile(root *os.Root, name string, r io.Reader, perm os.FileMode) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// git runs git in dir with args, and returns what it prints. What it
// writes to its standard error is the error's text.
func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("git %s: %s", args[0], msg)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.Bytes(), nil
}
