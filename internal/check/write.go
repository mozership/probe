package check

import (
	"fmt"
	"io"

	"github.com/mozership/probe/internal/style"
)

// Write prints findings to w, each on a line, and how many of them are
// errors and how many warnings, or that there are none. On a terminal the
// severities and the counts are colored. When annotate is not nil, what it
// returns for a finding is printed on the line after it, as it is.
func Write(w io.Writer, findings []Finding, annotate func(Finding) string) error {
	if len(findings) == 0 {
		_, err := fmt.Fprintln(w, "No problems found")
		return err
	}

	colored := style.ColoredOn(w)
	errs, warnings := 0, 0
	for _, f := range findings {
		if f.Severity == SeverityError {
			errs++
		} else {
			warnings++
		}
		line := f.String()
		if colored {
			line = f.line(mark(f.Severity).Emphasize(f.Severity))
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
		if annotate != nil {
			if _, err := fmt.Fprintln(w, annotate(f)); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "\n%s, %s\n", count(errs, SeverityError, colored), count(warnings, SeverityWarning, colored))
	return err
}

// mark is the status a finding of severity is shown as.
func mark(severity string) style.Mark {
	if severity == SeverityError {
		return style.Failure
	}
	return style.Warning
}

// count is how many findings of severity there are, in its color when
// colored. A count of none is never colored, so that a color says that
// there is one.
func count(n int, severity string, colored bool) string {
	s := fmt.Sprintf("%d %ss", n, severity)
	if n == 1 {
		s = "1 " + severity
	}
	if n > 0 && colored {
		s = mark(severity).Emphasize(s)
	}
	return s
}
