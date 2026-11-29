package mask

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestNew(t *testing.T) {
	env := map[string]string{
		"TOKEN":   "tok-123",
		"LONG":    "tok-123-and-more",
		"EMPTY":   "",
		"UNUSED":  "not-declared",
		"PASS":    "hunter2",
		"PASSDUP": "hunter2",
	}
	m := New([]string{"TOKEN", "LONG", "EMPTY", "MISSING", "PASS", "PASSDUP"}, env)

	tests := []struct {
		in, want string
	}{
		{"token=tok-123", "token=<secret:TOKEN>"},
		{"tok-123-and-more", "<secret:LONG>"},
		{"pw hunter2", "pw <secret:PASS>"},
		{"not-declared stays", "not-declared stays"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := m.String(tt.in); got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMasker_NilAndEmpty(t *testing.T) {
	var nilMasker *Masker
	if got := nilMasker.String("x"); got != "x" {
		t.Errorf("nil String = %q", got)
	}
	nilMasker.Learn(map[string]any{"authorization": "a"})

	var buf bytes.Buffer
	if w := nilMasker.Writer(&buf); w != &buf {
		t.Error("a nil masker should return the writer unchanged")
	}

	empty := New(nil, nil)
	if got := empty.String("anything"); got != "anything" {
		t.Errorf("empty String = %q", got)
	}
}

func TestEscapedForms(t *testing.T) {
	value := `a"b\c`
	forms := escapedForms(value)

	goQuoted := strconv.Quote(value)
	js, _ := json.Marshal(value)
	for _, want := range []string{
		value,
		goQuoted[1 : len(goQuoted)-1], // a\"b\\c
		string(js[1 : len(js)-1]),     // a\"b\\c
		`a\"b\c`,                      // a log line escaping only quotes
		`a\\"b\\c`,                    // Go quoted, then quotes escaped by the logger
		`a\\\"b\\\\c`,                 // quoted twice
		`a%22b%5Cc`,                   // percent-encoded in a form body
	} {
		found := false
		for _, f := range forms {
			if f == want {
				found = true
			}
		}
		if !found {
			t.Errorf("escapedForms(%q) is missing %q; got %q", value, want, forms)
		}
	}

	if got := escapedForms("plain"); len(got) != 1 {
		t.Errorf("a value nothing escapes should have one form, got %q", got)
	}
}

func TestMasker_StringHidesEscapedForms(t *testing.T) {
	secret := `s3cr"et\value`
	m := New([]string{"S"}, map[string]string{"S": secret})

	inputs := []string{
		fmt.Sprintf("%q", secret),
		fmt.Sprintf("%#v", map[string]any{"v": secret}),
		fmt.Sprintf("error=%q", fmt.Sprintf("Get %q", secret)),
	}
	for _, in := range inputs {
		out := m.String(in)
		if strings.Contains(out, "s3cr") {
			t.Errorf("String(%s) = %s, still shows the secret", in, out)
		}
	}
}

func TestMasker_ConcurrentLearnAndString(t *testing.T) {
	m := New(nil, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			m.Learn(map[string]any{"authorization": fmt.Sprintf("token-%d", i)})
		}(i)
		go func(i int) {
			defer wg.Done()
			_ = m.String(fmt.Sprintf("token-%d", i))
		}(i)
	}
	wg.Wait()

	for i := range 20 {
		if got := m.String(fmt.Sprintf("token-%d.", i)); got != "<redacted>." {
			t.Errorf("token-%d not learned: %q", i, got)
		}
	}
}

func TestMasker_Writer(t *testing.T) {
	m := New([]string{"S"}, map[string]string{"S": "sekret"})
	var buf bytes.Buffer
	w := m.Writer(&buf)

	in := []byte("log sekret line\n")
	n, err := w.Write(in)
	if err != nil || n != len(in) {
		t.Errorf("Write = %d, %v; want %d, nil", n, err, len(in))
	}
	if buf.String() != "log <secret:S> line\n" {
		t.Errorf("wrote %q", buf.String())
	}

	// Values learned after the writer was made are hidden too.
	m.Learn(map[string]any{"cookie": "late-cookie"})
	_, _ = w.Write([]byte("late-cookie\n"))
	if !strings.HasSuffix(buf.String(), "<redacted>\n") {
		t.Errorf("learned value not hidden: %q", buf.String())
	}
}

// TestNew_ShortSecret covers a declared secret too short to mask inside other
// text: replacing it wherever it appears would cut it out of unrelated words,
// which mangles the output and gives the value away by the letters missing
// from them. Where it is a whole value, it is masked.
func TestNew_ShortSecret(t *testing.T) {
	env := map[string]string{
		"ONE":   "x",
		"THREE": "dev",
		"KANJI": "秘密鍵",
		"FOUR":  "abcd",
		"EMPTY": "",
	}
	m := New([]string{"ONE", "THREE", "ONE", "KANJI", "FOUR", "EMPTY", "MISSING"}, env)

	tests := []struct {
		in, want string
	}{
		{"probe.StepContext", "probe.StepContext"},
		{"x", "x"},
		{"deploy to dev", "deploy to dev"},
		{"秘密鍵", "秘密鍵"},
		{"key abcd", "key <secret:FOUR>"},
	}
	for _, tt := range tests {
		if got := m.String(tt.in); got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	got := m.Map(map[string]any{
		"body":    "x",
		"headers": map[string]string{"X-Env": "dev"},
		"list":    []any{"秘密鍵", "xx"},
		"names":   []string{"dev", "devops"},
	})
	wantMap := map[string]any{
		"body":    "<secret:ONE>",
		"headers": map[string]any{"X-Env": "<secret:THREE>"},
		"list":    []any{"<secret:KANJI>", "xx"},
		"names":   []any{"<secret:THREE>", "devops"},
	}
	if !reflect.DeepEqual(got, wantMap) {
		t.Errorf("Map() = %#v, want %#v", got, wantMap)
	}
	if got := m.Value("x"); got != "<secret:ONE>" {
		t.Errorf("Value(%q) = %v", "x", got)
	}

	want := []string{"ONE", "THREE", "KANJI"}
	if got := m.TooShort(); !reflect.DeepEqual(got, want) {
		t.Errorf("TooShort() = %q, want %q", got, want)
	}
	if got := New([]string{"FOUR"}, env).TooShort(); len(got) != 0 {
		t.Errorf("a secret long enough to mask should not be reported, got %q", got)
	}
	var nilMasker *Masker
	if got := nilMasker.TooShort(); got != nil {
		t.Errorf("nil TooShort() = %q", got)
	}
}

// TestMasker_ShortCredential covers a credential learned at run time that is
// too short to mask in free text: it is left there, but Map still hides it
// under its key, or as the whole value it is, neither of which depends on
// its length.
func TestMasker_ShortCredential(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"password": "ab",
		"dsn":      "postgres://app:pw@db/main",
		"headers":  map[string]any{"cookie": "s=1"},
	})

	for _, in := range []string{"about a table", "pwd", "s=1x"} {
		if got := m.String(in); got != in {
			t.Errorf("String(%q) = %q, want it unchanged", in, got)
		}
	}

	got := m.Map(map[string]any{
		"password": "ab",
		"headers":  map[string]any{"Cookie": "s=1", "Accept": "about"},
	})
	if got := m.Map(map[string]any{"echo": "ab"}); got["echo"] != redactedValue {
		t.Errorf("a whole value equal to the credential = %v, want %s", got["echo"], redactedValue)
	}
	if got["password"] != redactedValue {
		t.Errorf("password = %v, want %s", got["password"], redactedValue)
	}
	headers := got["headers"].(map[string]any)
	if headers["Cookie"] != redactedValue || headers["Accept"] != "about" {
		t.Errorf("headers = %v", headers)
	}
}

// benchMasker is a masker with a declared secret and a learned credential,
// as a typical run has.
func benchMasker() *Masker {
	m := New([]string{"TOKEN"}, map[string]string{"TOKEN": "tok-1234567890"})
	m.Learn(map[string]any{"headers": map[string]any{"authorization": "Bearer runtime-token"}})
	return m
}

func BenchmarkString(b *testing.B) {
	body := strings.Repeat(`{"id":1,"name":"alice","email":"alice@example.com","home":"https://example.com/alice"},`, 2000)
	cases := map[string]string{
		"plain line":    "00:16:02.765 [check] ▸ GET /users returned 200 in 12ms",
		"line with url": `level=info msg="connecting" url=https://api.example.com/v1/users?page=2`,
		"url password":  `level=error msg="dial failed" dsn=postgres://app:pw@db:5432/main err="connection refused"`,
		"query token":   `level=info msg="GET" url=https://api.example.com/v1/users?page=2&token=t0k-abc`,
		"large body":    body,
	}
	m := benchMasker()
	for name, s := range cases {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(s)))
			for b.Loop() {
				_ = m.String(s)
			}
		})
	}
}

// The generation changes when String would mask more, and only then.
func TestGeneration(t *testing.T) {
	var none *Masker
	if g := none.Generation(); g != 0 {
		t.Errorf("nil Generation() = %d, want 0", g)
	}

	m := New([]string{"TOKEN"}, map[string]string{"TOKEN": "s3cr3t-token-value"})
	g := m.Generation()

	m.Learn(map[string]any{"headers": map[string]any{"X-Trace": "abc"}})
	if got := m.Generation(); got != g {
		t.Errorf("Generation() after learning nothing = %d, want %d", got, g)
	}

	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer a-token-learned-at-run-time"}})
	if got := m.Generation(); got == g {
		t.Errorf("Generation() after learning a credential = %d, want another than %d", got, g)
	}
	g = m.Generation()

	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer a-token-learned-at-run-time"}})
	if got := m.Generation(); got != g {
		t.Errorf("Generation() after learning the same credential again = %d, want %d", got, g)
	}

	// A value too short to mask inside other text changes what Value masks,
	// so it changes the generation too.
	m.Learn(map[string]any{"headers": map[string]any{"Cookie": "a=1"}})
	if got := m.Generation(); got == g {
		t.Errorf("Generation() after learning a short credential = %d, want another than %d", got, g)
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
