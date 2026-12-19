// Package gittree writes out the files a git commit holds, so that a
// workflow can be read as it was at that commit, with the files it
// includes.
package gittree

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// Top returns the top of the work tree of the git repository that holds
// dir, with its links resolved.
func Top(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(string(out)))
}

// Export writes the files of the tree of rev, a commit of the repository
// whose work tree's top is top, under to, which is to exist. Only regular
// files and directories are written: a link, which may point out of to, is
// left out.
func Export(ctx context.Context, top, rev, to string) error {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return fmt.Errorf("%q is not a git revision", rev)
	}
	tree, err := git(ctx, top, nil, "rev-parse", "--verify", "--quiet", rev+"^{tree}")
	if err != nil {
		return fmt.Errorf("%s is not a commit of the repository at %s", rev, top)
	}

	root, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := untar(r, root)
		// The rest is read, so that git is not left writing to a pipe
		// that nothing reads.
		_, _ = io.Copy(io.Discard, r)
		done <- err
	}()
	_, gitErr := git(ctx, top, w, "archive", "--format=tar", strings.TrimSpace(string(tree)))
	_ = w.CloseWithError(gitErr)
	if err := <-done; err != nil {
		return err
	}
	return gitErr
}

// untar writes the regular files and the directories of the tar r under
// root.
func untar(r io.Reader, root *os.Root) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if name == "." || !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if dir := path.Dir(name); dir != "." {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return err
				}
			}
			if err := writeFile(root, name, tr, h.FileInfo().Mode().Perm()); err != nil {
				return err
			}
		}
	}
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

// git runs git in dir with args, writing what it prints to stdout when it
// is given, and returning it otherwise. What it writes to its standard
// error is the error's text.
func git(ctx context.Context, dir string, stdout io.Writer, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	if stdout != nil {
		cmd.Stdout = stdout
	}
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("git %s: %s", args[0], msg)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.Bytes(), nil
}
