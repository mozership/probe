// Package envfile reads files of environment variables, one NAME=value a
// line, as the .env files many tools keep beside a project.
package envfile

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Var is a variable a file sets.
type Var struct {
	Name  string
	Value string
}

// Read reads the variables of the file at path, in the order they are
// written. An error names the file and the line.
func Read(path string) ([]Var, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	vars, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s:%w", path, err)
	}
	return vars, nil
}

// Parse reads variables from r, in the order they are written:
//
//	# a comment
//	NAME=value
//	export NAME=value
//	NAME="a value with spaces, \n for a newline and \" for a quote"
//	NAME='a value taken as it is, $ and \ included'
//	NAME=value # a comment after a value that is not quoted
//
// A value that is not quoted has the spaces around it removed. A value in
// double quotes may go on over several lines. Nothing is expanded: $OTHER
// in a value is those characters. A name written twice is returned twice,
// for the last to win.
//
// An error starts with the line it is about, as "3: ...".
func Parse(r io.Reader) ([]Var, error) {
	var vars []Var
	l := newLines(r)
	for l.next() {
		// The spaces at the end of the line are kept until the value is
		// known not to be quoted: in quotes that go on over lines they
		// are part of the value.
		text := strings.TrimLeft(strings.TrimPrefix(l.text(), "\xef\xbb\xbf"), " \t")
		if trimmed := strings.TrimSpace(text); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(text, "export "); ok {
			text = strings.TrimLeft(rest, " \t")
		}

		name, value, ok := strings.Cut(text, "=")
		name = strings.TrimSpace(name)
		if !ok {
			return nil, l.errorf("%q is not NAME=value", strings.TrimSpace(text))
		}
		if !validName(name) {
			return nil, l.errorf("%q is not a name of an environment variable: letters, digits and _, not starting with a digit", name)
		}

		value, err := l.value(name, strings.TrimLeft(value, " \t"))
		if err != nil {
			return nil, err
		}
		vars = append(vars, Var{Name: name, Value: value})
	}
	if err := l.err(); err != nil {
		return nil, err
	}
	return vars, nil
}

// lines reads the lines of a file, and counts them for the errors.
type lines struct {
	sc *bufio.Scanner
	n  int
}

func newLines(r io.Reader) *lines {
	sc := bufio.NewScanner(r)
	// A value may be long, such as a certificate, so a line may be longer
	// than a scanner takes by default.
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	return &lines{sc: sc}
}

func (l *lines) next() bool {
	if !l.sc.Scan() {
		return false
	}
	l.n++
	return true
}

func (l *lines) text() string { return l.sc.Text() }

// errorf returns an error about the line read last.
func (l *lines) errorf(format string, args ...any) error {
	return fmt.Errorf("%d: "+format, append([]any{l.n}, args...)...)
}

// err returns why the lines could not be read to the end, or nil when they
// were.
func (l *lines) err() error {
	if err := l.sc.Err(); err != nil {
		return fmt.Errorf("%d: %w", l.n+1, err)
	}
	return nil
}

// value returns the value of name that s, what comes after its =, writes.
// It reads the lines a value in double quotes goes on over.
func (l *lines) value(name, s string) (string, error) {
	switch {
	case strings.HasPrefix(s, `"`):
		return l.doubleQuoted(name, s[1:])
	case strings.HasPrefix(s, `'`):
		end := strings.IndexByte(s[1:], '\'')
		if end < 0 {
			return "", l.errorf("%s: the single quote is not closed", name)
		}
		if err := onlyComment(s[end+2:]); err != nil {
			return "", l.errorf("%s: %w", name, err)
		}
		return s[1 : end+1], nil
	default:
		// A # starts a comment when a space or a tab comes before it,
		// so that a value such as a URL with a fragment keeps its own.
		return strings.TrimSpace(uncomment(s)), nil
	}
}

// doubleQuoted returns the value of name that starts with body, after its
// double quote. It goes on until the quote that closes it, on this line or
// on one after it.
func (l *lines) doubleQuoted(name, body string) (string, error) {
	notClosed := l.errorf("%s: the double quote is not closed", name)
	for {
		unquoted, rest, closed := unquoteDouble(body)
		if closed {
			if err := onlyComment(rest); err != nil {
				return "", l.errorf("%s: %w", name, err)
			}
			return unquoted, nil
		}
		if !l.next() {
			// A file that could not be read to its end is told as that,
			// not as a quote left open.
			if err := l.err(); err != nil {
				return "", err
			}
			return "", notClosed
		}
		body += "\n" + l.text()
	}
}

// uncomment returns s, a value that is not quoted, without the comment
// after it: what starts at a # that comes first or after a space or a tab.
func uncomment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

// unquoteDouble reads s, what comes after an opening double quote, up to
// the quote that closes it, and returns what is quoted with its escapes
// replaced, and what comes after the closing quote. closed is false when s
// ends before the quote is closed.
func unquoteDouble(s string) (value, rest string, closed bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			return b.String(), s[i+1:], true
		case '\\':
			if i+1 >= len(s) {
				return "", "", false
			}
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"', '\\', '$':
				b.WriteByte(s[i])
			default:
				// Any other escape is kept as it is written.
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return "", "", false
}

// onlyComment returns an error unless s, what comes after a closing quote,
// is empty or a comment.
func onlyComment(s string) error {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "#") {
		return nil
	}
	return fmt.Errorf("unexpected %q after the closing quote", s)
}

// validName reports whether name can be the name of an environment
// variable: letters, digits and _, not starting with a digit.
func validName(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		switch {
		case c == '_', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
