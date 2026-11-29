package fielderr

import (
	"errors"
	"testing"

	"github.com/mozership/probe/internal/expr"
)

func TestRedactCredentials(t *testing.T) {
	templateErr := &expr.TemplateError{Template: "{{vars.pw}}", Err: errors.New("unknown name pw")}
	other := errors.New("two keys come to one")

	tests := []struct {
		name   string
		with   map[string]any
		err    *expr.FieldError
		hidden bool
	}{
		{"credential key", nil, &expr.FieldError{Path: "with.password", Err: templateErr}, true},
		{"credential header", nil, &expr.FieldError{Path: "with.headers.authorization", Err: templateErr}, true},
		{"credential in a list", nil, &expr.FieldError{Path: "with.headers.cookie[0]", Err: templateErr}, true},
		{"credential named by a template", nil, &expr.FieldError{Path: "with.headers.{{vars.h}}", EvaluatedPath: "with.headers.authorization", Err: templateErr}, true},
		{"plain key", nil, &expr.FieldError{Path: "with.body", Err: templateErr}, false},
		{"credential key with another error", nil, &expr.FieldError{Path: "with.password", Err: other}, false},
		{
			"URL with a template in its user info",
			map[string]any{"url": "redis://app:{{vars.pw}}@host"},
			&expr.FieldError{Path: "with.url", Err: templateErr}, true,
		},
		{
			"URL with a template in its path",
			map[string]any{"url": "https://host/{{vars.path}}"},
			&expr.FieldError{Path: "with.url", Err: templateErr}, false,
		},
		{
			"URL in a list",
			map[string]any{"targets": map[string]any{"url": []any{"https://host", "redis://app:{{vars.pw}}@host"}}},
			&expr.FieldError{Path: "with.targets.url[1]", Err: templateErr}, true,
		},
		{
			"URL not found by its path",
			map[string]any{},
			&expr.FieldError{Path: "with.url", Err: templateErr}, true,
		},
		{
			"URL that is not a string",
			map[string]any{"url": map[string]any{"host": "{{vars.host}}"}},
			&expr.FieldError{Path: "with.url", Err: templateErr}, false,
		},
		{
			"path through a value that is not a map",
			map[string]any{"targets": "redis://app:{{vars.pw}}@host"},
			&expr.FieldError{Path: "with.targets.url", Err: templateErr}, true,
		},
		{
			"URL index out of range",
			map[string]any{"url": []any{"https://host"}},
			&expr.FieldError{Path: "with.url[3]", Err: templateErr}, true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RedactCredentials(errors.Join(tt.err, other), tt.with)
			errs := unjoin(got)
			if len(errs) != 2 {
				t.Fatalf("got %d errors, want 2: %v", len(errs), got)
			}
			if errs[1] != other {
				t.Errorf("an error that is not a field error should be kept, got %v", errs[1])
			}
			var fe *expr.FieldError
			if !errors.As(errs[0], &fe) {
				t.Fatalf("got %T, want a field error", errs[0])
			}
			if fe.Path != tt.err.Path || fe.EvaluatedPath != tt.err.EvaluatedPath {
				t.Errorf("paths = %q, %q, want %q, %q", fe.Path, fe.EvaluatedPath, tt.err.Path, tt.err.EvaluatedPath)
			}
			if hidden := fe.Err == errCredentialTemplate; hidden != tt.hidden {
				t.Errorf("hidden = %v, want %v: %v", hidden, tt.hidden, fe.Err)
			}
		})
	}
}
