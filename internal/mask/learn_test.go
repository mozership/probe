package mask

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMasker_Learn(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"url": "http://x",
		"headers": map[string]any{
			"AUTHORIZATION": "Bearer runtime-token",
		},
		"nested": []any{
			map[string]any{"set-cookie": []any{"sid=abc123", "theme=dark"}},
		},
		"plain": map[string]string{"Cookie": "jar=789"},
	})

	for in, want := range map[string]string{
		"sent Bearer runtime-token": "sent <redacted>",
		"sid=abc123; theme=dark":    "<redacted>; <redacted>",
		"jar=789":                   "<redacted>",
		"http://x":                  "http://x",
	} {
		if got := m.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}

	// A declared secret keeps its label even when it is also learned.
	d := New([]string{"T"}, map[string]string{"T": "Bearer tok"})
	d.Learn(map[string]any{"authorization": "Bearer tok"})
	if got := d.String("Bearer tok"); got != "<secret:T>" {
		t.Errorf("declared label should win, got %q", got)
	}
}

func TestMasker_Learned(t *testing.T) {
	var none *Masker
	if got := none.Learned(); got != nil {
		t.Errorf("Learned() of a nil Masker = %v, want nil", got)
	}

	m := New([]string{"T"}, map[string]string{"T": "declared-secret"})
	m.Learn(map[string]any{"password": "e2e-password", "headers": map[string]any{"authorization": "Bearer e2e-token"}})
	m.Learn(map[string]any{"password": "e2e-password", "user": "e2e"})
	got := m.Learned()
	slices.Sort(got)
	want := []string{"Bearer e2e-token", "e2e-password", "e2e-token"}
	if !slices.Equal(got, want) {
		t.Errorf("Learned() = %v, want %v", got, want)
	}

	// What one masker learned, another learns from under credentials, as
	// the run that embeds a job does from its result.
	parent := New(nil, nil)
	parent.Learn(map[string]any{"res": map[string]any{"credentials": []any{"e2e-password", "ab"}}})
	if out := parent.String("e2e-password"); out != "<redacted>" {
		t.Errorf("String() = %q, want <redacted>", out)
	}
	if out := parent.Value("ab"); out != "<redacted>" {
		t.Errorf("Value() of a short credential = %v, want <redacted>", out)
	}
}

// A password passed to an action is hidden even when the workflow does not
// declare it as a secret, wherever the action or Probe shows it.
func TestMasker_LearnCredentialParams(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"host":           "imap.example.com",
		"Password":       "imap-pass",
		"key_passphrase": "key-pass",
		"user":           "alice",
	})

	got := m.String(`dial alice:imap-pass with "key-pass" at imap.example.com`)
	want := `dial alice:<redacted> with "<redacted>" at imap.example.com`
	if got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	r := New(nil, nil).Map(map[string]any{"password": "p", "user": "alice"})
	if r["password"] != redactedValue || r["user"] != "alice" {
		t.Errorf("Map() = %v, want the password redacted and the user kept", r)
	}
}

// TestMasker_LearnFormPassword checks that a password sent in a form body,
// where it is percent-encoded, is hidden there as well.
func TestMasker_LearnFormPassword(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"form": map[string]any{"user": "alice", "password": "p@ss word&x"},
	})

	got := m.String("password=p%40ss+word%26x&user=alice")
	want := "password=<redacted>&user=alice"
	if got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

// TestMasker_Cookies checks that the cookies the http action sends and
// receives are hidden by value, with their names kept.
func TestMasker_Cookies(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{"cookies": map[string]any{"session": "e2e-cookie-value"}})
	if got := m.String("sent e2e-cookie-value"); got != "sent <redacted>" {
		t.Errorf("String() = %q", got)
	}

	got := m.Map(map[string]any{
		"res": map[string]any{"cookies": map[string]any{"session": "abc", "lang": "ja"}},
		"req": map[string]any{"cookies": map[string]string{"token": "t"}},
	})
	want := map[string]any{
		"res": map[string]any{"cookies": map[string]any{"session": redactedValue, "lang": redactedValue}},
		"req": map[string]any{"cookies": map[string]any{"token": redactedValue}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Map() = %v, want %v", got, want)
	}
}

func TestMasker_LearnDSNPassword(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
		in   string
		want string
	}{
		{
			name: "postgres",
			dsn:  "postgres://app:pg-secret@db:5432/main?sslmode=disable",
			in:   "connect postgres://app:pg-secret@db:5432/main?sslmode=disable",
			want: "connect postgres://app:<redacted>@db:5432/main?sslmode=disable",
		},
		{
			name: "mysql with a tcp address",
			dsn:  "mysql://app:my-secret@tcp(db:3306)/main",
			in:   "app:my-secret@tcp(db:3306)/main",
			want: "app:<redacted>@tcp(db:3306)/main",
		},
		{
			name: "an @ in the password",
			dsn:  "mysql://app:p@ss@db/main",
			in:   "app:p@ss@db",
			want: "app:<redacted>@db",
		},
		{
			name: "percent-encoded",
			dsn:  "postgres://app:a%2Fb%40c@db/main",
			in:   "raw a%2Fb%40c decoded a/b@c",
			want: "raw <redacted> decoded <redacted>",
		},
		{
			name: "no path, an @ in the query",
			dsn:  "postgres://app:sample-pass@db?application_name=ops@example.com",
			in:   "app:sample-pass@db?application_name=ops@example.com",
			want: "app:<redacted>@db?application_name=ops@example.com",
		},
		{
			name: "a fragment",
			dsn:  "postgres://app:frag-pass@db#a@b",
			in:   "frag-pass db#a@b",
			want: "<redacted> db#a@b",
		},
		{
			name: "no password",
			dsn:  "postgres://app@db/main",
			in:   "postgres://app@db/main",
			want: "postgres://app@db/main",
		},
		{
			name: "sqlite",
			dsn:  "file:./data.db",
			in:   "file:./data.db",
			want: "file:./data.db",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(nil, nil)
			m.Learn(map[string]any{"dsn": tt.dsn, "query": "select 1"})
			if got := m.String(tt.in); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMasker_LearnDSNInStringMap(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"conn": map[string]string{"dsn": "postgres://app:typed-pass@db/main"},
	})
	if got := m.String("typed-pass"); got != redactedValue {
		t.Errorf("String() = %q, want the DSN password hidden", got)
	}
}

// A password written without quotes is a number in the workflow, but the
// action receives the same digits, so they are hidden too.
func TestMasker_LearnNumericCredential(t *testing.T) {
	tests := []struct {
		name  string
		value any
		in    string
	}{
		{name: "int", value: 482915, in: "pass 482915"},
		{name: "uint64", value: uint64(482915), in: "pass 482915"},
		{name: "float64", value: float64(482915), in: "pass 482915"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(nil, nil)
			m.Learn(map[string]any{"password": tt.value})
			if got := m.String(tt.in); got != "pass "+redactedValue {
				t.Errorf("String(%q) = %q, want the number hidden", tt.in, got)
			}
		})
	}

	m := New(nil, nil)
	m.Learn(map[string]any{"password": true})
	if got := m.String("enabled: true"); got != "enabled: true" {
		t.Errorf("String() = %q, want a boolean password not to hide every true", got)
	}
}

// TestMasker_LearnActionCredentials checks the credentials of actions that
// are not built in: the password in the URL an action connects to, and the
// secret key and session token of object storage.
func TestMasker_LearnActionCredentials(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"url":               "redis://app:redis-secret@cache:6379/0",
		"access_key_id":     "AKIAEXAMPLE",
		"secret_access_key": "s3-secret",
		"session_token":     "s3-token",
	})
	in := "redis://app:redis-secret@cache:6379/0 AKIAEXAMPLE s3-secret s3-token"
	want := "redis://app:<redacted>@cache:6379/0 AKIAEXAMPLE <redacted> <redacted>"
	if got := m.String(in); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// A URL without a password has nothing to hide.
	m = New(nil, nil)
	m.Learn(map[string]any{"url": "https://api.example.com/users?page=2&q=visible"})
	if got := m.String("https://api.example.com/users?page=2&q=visible"); got != "https://api.example.com/users?page=2&q=visible" {
		t.Errorf("String() = %q, want the URL as it is", got)
	}
}

// The credentials of an Authorization header are learned on their own as
// well as with their scheme: a token is told without it as often, such as in
// a response that returned it, or in what an action says it used.
func TestLearn_AuthorizationCredentials(t *testing.T) {
	m := New(nil, nil)
	m.Learn(map[string]any{
		"headers": map[string]any{
			"Authorization":       "Bearer eyJ-a-token-learned",
			"Proxy-Authorization": []any{"Basic cHJveHk6cGFzcw=="},
		},
	})
	m.Learn(map[string]any{"headers": map[string]string{"authorization": "  Token  tok-from-a-string-map  "}})

	for in, want := range map[string]string{
		"Authorization: Bearer eyJ-a-token-learned": "Authorization: <redacted>",
		`{"access_token":"eyJ-a-token-learned"}`:    `{"access_token":"<redacted>"}`,
		"proxy cHJveHk6cGFzcw==":                    "proxy <redacted>",
		"found tok-from-a-string-map":               "found <redacted>",
	} {
		if got := m.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}

	// The scheme alone is not a credential, nor is a value with no scheme
	// anything but itself, nor a header other than those of authorization.
	m = New(nil, nil)
	m.Learn(map[string]any{"headers": map[string]any{
		"Authorization": "a-bare-token-value",
		"Cookie":        "session abcdefgh",
	}})
	for in, want := range map[string]string{
		"Bearer is a scheme":        "Bearer is a scheme",
		"a-bare-token-value":        "<redacted>",
		"session and abcdefgh only": "session and abcdefgh only",
	} {
		if got := m.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCredentials(t *testing.T) {
	for in, want := range map[string]string{
		"Bearer abc.def":             "abc.def",
		"  Token   xyz  ":            "xyz",
		"Digest username=\"a\", r=1": `username="a", r=1`,
		"no-scheme":                  "",
		"Bearer ":                    "",
		"a=b c":                      "",
		"":                           "",
	} {
		if got := credentials(in); got != want {
			t.Errorf("credentials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLearn_BasicAuth(t *testing.T) {
	// "Basic " + base64("alice@example.test:pa55-word")
	const header = "Basic YWxpY2VAZXhhbXBsZS50ZXN0OnBhNTUtd29yZA=="
	const token = "YWxpY2VAZXhhbXBsZS50ZXN0OnBhNTUtd29yZA=="

	m := New(nil, nil)
	m.Learn(map[string]any{
		"url": "http://localhost",
		"basic_auth": map[string]any{
			"username": "alice@example.test",
			"password": "pa55-word",
		},
	})

	for _, in := range []string{
		"authorization: " + header,
		"map[authorization:" + header + "]",
		"credentials " + token,
		"password pa55-word",
	} {
		got := m.String(in)
		if strings.Contains(got, token) || strings.Contains(got, "pa55-word") {
			t.Errorf("String(%q) = %q, the credentials are not hidden", in, got)
		}
	}
	if got := m.String("user alice@example.test"); got != "user alice@example.test" {
		t.Errorf("the username alone should stay visible, got %q", got)
	}
}

func TestLearn_BasicAuthNumericPassword(t *testing.T) {
	// "Basic " + base64("bob:1000000"), as the http action sends a password
	// decoded as a float.
	const token = "Ym9iOjEwMDAwMDA="

	m := New(nil, nil)
	m.Learn(map[string]any{"basic_auth": map[string]any{"username": "bob", "password": float64(1000000)}})
	if got := m.String("Basic " + token); strings.Contains(got, token) {
		t.Errorf("the header of a numeric password is not hidden: %q", got)
	}
}

func TestLearn_BasicAuthMistypedKey(t *testing.T) {
	// The http action refuses pass, but logs its parameters before that.
	m := New(nil, nil)
	m.Learn(map[string]any{"basic_auth": map[string]any{"username": "alice", "pass": "mistyped-secret"}})
	if got := m.String("pass:mistyped-secret"); strings.Contains(got, "mistyped-secret") {
		t.Errorf("a credential under a mistyped key is not hidden: %q", got)
	}
	if got := m.String("username:alice"); got != "username:alice" {
		t.Errorf("the username should stay visible, got %q", got)
	}
}

func TestLearn_BasicAuthLargeNumber(t *testing.T) {
	// 9007199254740993 cannot be a float64, and reaches the action as
	// 9007199254740992, from which it builds the header:
	// "Basic " + base64("bob:9007199254740992").
	const token = "Ym9iOjkwMDcxOTkyNTQ3NDA5OTI="

	m := New(nil, nil)
	m.Learn(map[string]any{"basic_auth": map[string]any{"username": "bob", "password": uint64(9007199254740993)}})
	for _, in := range []string{"Basic " + token, "password:9007199254740992", "password:9007199254740993"} {
		if got := m.String(in); strings.Contains(got, "9007199254740") || strings.Contains(got, token) {
			t.Errorf("String(%q) = %q, the credential is not hidden", in, got)
		}
	}
}
