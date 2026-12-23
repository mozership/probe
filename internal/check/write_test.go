package check

import (
	"strings"
	"testing"
)

func TestWrite(t *testing.T) {
	unknown := Finding{Severity: SeverityError, File: "w.yml", Line: 5, Where: `job 0 "J"`, Message: "unknown error"}
	weak := Finding{Severity: SeverityWarning, File: "w.yml", Line: 7, Message: "it has no test"}
	annotate := func(f Finding) string { return "::" + f.Severity + "::" + f.Message }

	tests := []struct {
		name     string
		findings []Finding
		annotate func(Finding) string
		env      map[string]string
		want     string
	}{
		{"nothing found", nil, nil, map[string]string{"FORCE_COLOR": "1"}, "No problems found\n"},
		{"no color", []Finding{unknown, weak}, nil, nil,
			"w.yml:5: error: job 0 \"J\": unknown error\nw.yml:7: warning: it has no test\n\n1 error, 1 warning\n"},
		{"in a step of a run on a terminal", []Finding{weak, weak}, nil, map[string]string{"PROBE_TTY": "1"},
			"w.yml:7: warning: it has no test\nw.yml:7: warning: it has no test\n\n0 errors, 2 warnings\n"},
		{"color", []Finding{unknown, weak}, nil, map[string]string{"FORCE_COLOR": "1"},
			"w.yml:5: <red>error</>: job 0 \"J\": unknown error\nw.yml:7: <yellow>warning</>: it has no test\n\n<red>1 error</>, <yellow>1 warning</>\n"},
		{"a count of none has no color", []Finding{weak}, nil, map[string]string{"FORCE_COLOR": "1"},
			"w.yml:7: <yellow>warning</>: it has no test\n\n0 errors, <yellow>1 warning</>\n"},
		{"an annotation has no color", []Finding{weak}, annotate, map[string]string{"FORCE_COLOR": "1"},
			"w.yml:7: <yellow>warning</>: it has no test\n::warning::it has no test\n\n0 errors, <yellow>1 warning</>\n"},
	}
	names := strings.NewReplacer("\x1b[31;1m", "<red>", "\x1b[33;1m", "<yellow>", "\x1b[0;22m", "</>")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{"FORCE_COLOR", "NO_COLOR", "PROBE_TTY"} {
				t.Setenv(name, tt.env[name])
			}
			var b strings.Builder
			if err := Write(&b, tt.findings, tt.annotate); err != nil {
				t.Fatal(err)
			}
			if got := names.Replace(b.String()); got != tt.want {
				t.Errorf("Write() wrote\n%q, want\n%q", got, tt.want)
			}
		})
	}
}
