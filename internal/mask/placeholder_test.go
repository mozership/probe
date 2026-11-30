package mask

import (
	"reflect"
	"testing"
)

func TestPlaceholderMatchesWhatAMaskerWrites(t *testing.T) {
	m := New([]string{"API_TOKEN", "API TOKEN"}, map[string]string{"API_TOKEN": "tok-123456", "API TOKEN": "spaced-secret"})
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer abcdefgh"}})
	got := m.Value("tok-123456 spaced-secret Bearer abcdefgh").(string)
	want := []string{"<secret:API_TOKEN>", "<secret:API TOKEN>", "<redacted>"}
	found := Placeholder.FindAllString(got, -1)
	if len(found) != len(want) {
		t.Fatalf("Placeholder in %q = %q, want %q", got, found, want)
	}
	for i := range want {
		if found[i] != want[i] {
			t.Errorf("Placeholder in %q = %q, want %q", got, found, want)
		}
	}
}

func TestHides(t *testing.T) {
	m := New([]string{"S"}, map[string]string{"S": "sekret"})
	for _, s := range []string{m.String("a sekret"), redactedValue, "x" + redactedValue, m.String("https://u:p@h/")} {
		if !Hides(s) {
			t.Errorf("Hides(%q) = false", s)
		}
	}
	for _, s := range []string{"", "plain", "<secret", "redacted"} {
		if Hides(s) {
			t.Errorf("Hides(%q) = true", s)
		}
	}
}

func TestPlaceholder(t *testing.T) {
	tests := map[string][]string{
		"<redacted>":             {"<redacted>"},
		"<secret:A B>":           {"<secret:A B>"},
		"<secret:>":              nil,
		"<secret:a<b>":           nil,
		"<secret:a\nb>":          nil,
		"x<redacted>y<secret:N>": {"<redacted>", "<secret:N>"},
		"<Redacted>":             nil,
	}
	for in, want := range tests {
		if got := Placeholder.FindAllString(in, -1); !reflect.DeepEqual(got, want) {
			t.Errorf("Placeholder in %q = %q, want %q", in, got, want)
		}
	}
}
