package mask

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestUserinfo(t *testing.T) {
	tests := []struct{ in, want string }{
		{"redis://app:pw@cache:6379/0", "app:pw"},
		{"redis://app@cache", "app"},
		{"redis://:p@ss@cache", ":p@ss"},
		{"mysql://root:pw@tcp(db:3306)/app", "root:pw"},
		{"https://example.com/a@b", ""},
		{"https://example.com?to=a@b", ""},
		{"redis://cache:6379", ""},
		{"cache:6379", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Userinfo(tt.in); got != tt.want {
			t.Errorf("Userinfo(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if !HoldsURL("URL") || !HoldsURL("dsn") || HoldsURL("endpoint") {
		t.Error("HoldsURL should name url and dsn, in any case, and nothing else")
	}
}

// TestMasker_StringRedactsURLPasswords covers the password of a URL in free
// text, such as a driver's error or a remote quoted in a response body,
// which is hidden by its place in the URL, whatever its length and though
// it was never learned.
func TestMasker_StringRedactsURLPasswords(t *testing.T) {
	m := New(nil, nil)
	tests := []struct {
		name, in, want string
	}{
		{"in quotes", `dial "postgres://app:pw@db/main": refused`, `dial "postgres://app:<redacted>@db/main": refused`},
		{"in single quotes", `remote 'https://x-access-token:abc@github.com/o/r.git'`, `remote 'https://x-access-token:<redacted>@github.com/o/r.git'`},
		{"key=value", `level=error dsn=mysql://root:a@tcp(db:3306)/app err=refused`, `level=error dsn=mysql://root:<redacted>@tcp(db:3306)/app err=refused`},
		{"several on a line", `from redis://u:p1@a:6379 to redis://v:p2@b:6379/1`, `from redis://u:<redacted>@a:6379 to redis://v:<redacted>@b:6379/1`},
		{"at the end", "url=amqp://guest:guest@mq", "url=amqp://guest:<redacted>@mq"},
		{"no password", `GET https://example.com/a@b?q=c@d#e@f`, `GET https://example.com/a@b?q=c@d#e@f`},
		{"user only", `ssh://git@github.com/o/r and redis://app@cache`, `ssh://git@github.com/o/r and redis://app@cache`},
		{"empty password", `redis://app:@cache`, `redis://app:@cache`},
		{"password only", `redis://:secret@cache`, `redis://:<redacted>@cache`},
		{"ipv6 host", `http://u:p@[::1]:8080/x and http://[fe80::1]:80/`, `http://u:<redacted>@[::1]:8080/x and http://[fe80::1]:80/`},
		{"password with @ and :", `redis://app:p@ss:w@rd@cache:6379`, `redis://app:<redacted>@cache:6379`},
		{"ambiguous user with @", `http://a@b:c@d/`, `http://a@b:<redacted>@d/`},
		{"percent-encoded", `postgres://app:p%40ss%3Aw@db/main`, `postgres://app:<redacted>@db/main`},
		{"an email after a url", `see https://example.com/docs or mail me@example.com`, `see https://example.com/docs or mail me@example.com`},
		{"no scheme", `app:pw@db and me@example.com`, `app:pw@db and me@example.com`},
		{"json", `{"remote":"https://x:tok@github.com","by":"me@example.com"}`, `{"remote":"https://x:<redacted>@github.com","by":"me@example.com"}`},
		{"already redacted", `postgres://app:<redacted>@db/main`, `postgres://app:<redacted>@db/main`},
		{"multi-line", "a\nhttps://u:p@h\nb", "a\nhttps://u:<redacted>@h\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.String(tt.in); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
			}
			// Masking twice, as a masked map printed through a masking
			// writer is, changes nothing more.
			if got := m.String(m.String(tt.in)); got != tt.want {
				t.Errorf("String twice = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMasker_StringRedactsURLPasswordsEscaped covers a URL quoted by Go or
// encoded as JSON, neither of which escapes a slash or an @, so the password
// is found as it is in plain text.
func TestMasker_StringRedactsURLPasswordsEscaped(t *testing.T) {
	m := New(nil, nil)
	url := "postgres://app:pw@db/main"
	js, _ := json.Marshal(map[string]string{"dsn": url})
	for _, in := range []string{fmt.Sprintf("%q", url), fmt.Sprintf("%q", fmt.Sprintf("open %q", url)), string(js)} {
		out := m.String(in)
		if strings.Contains(out, ":pw@") || !strings.Contains(out, "app:<redacted>@db") {
			t.Errorf("String(%s) = %s", in, out)
		}
	}
}

// TestMasker_StringRedactsURLPasswordsInLongBody covers a large response body
// holding a URL with a password among many without one.
func TestMasker_StringRedactsURLPasswordsInLongBody(t *testing.T) {
	m := New(nil, nil)
	item := `{"home":"https://example.com/u","mail":"u@example.com"},`
	body := strings.Repeat(item, 5000) + `{"remote":"https://x-access-token:ghs_abc@github.com/o/r"}` + strings.Repeat(item, 5000)
	want := strings.Repeat(item, 5000) + `{"remote":"https://x-access-token:<redacted>@github.com/o/r"}` + strings.Repeat(item, 5000)
	if got := m.String(body); got != want {
		t.Error("the long body was not masked as expected")
	}
}

// TestMasker_SecretURLStaysWhole covers a declared secret that is itself a
// URL with a password: it is still replaced with its label as a whole, not
// left with only its password hidden.
func TestMasker_SecretURLStaysWhole(t *testing.T) {
	m := New([]string{"DSN"}, map[string]string{"DSN": "postgres://app:long-password@db/main"})
	for in, want := range map[string]string{
		"open postgres://app:long-password@db/main: refused":   "open <secret:DSN>: refused",
		`open "postgres://app:long-password@db/main": refused`: `open "<secret:DSN>": refused`,
	} {
		if got := m.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
	if got := m.Map(map[string]any{"dsn": "postgres://app:long-password@db/main"}); got["dsn"] != "<secret:DSN>" {
		t.Errorf("Map dsn = %v", got["dsn"])
	}
}

// TestMasker_WriterRedactsURLPasswords covers a log line written through the
// masking writer, such as an action's own log record.
func TestMasker_WriterRedactsURLPasswords(t *testing.T) {
	var buf bytes.Buffer
	w := New(nil, nil).Writer(&buf)
	_, _ = io.WriteString(w, "[ERROR] connect redis://app:pw@cache:6379/0: refused\n")
	if got, want := buf.String(), "[ERROR] connect redis://app:<redacted>@cache:6379/0: refused\n"; got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
}

// TestMasker_StringRedactsQueryCredentials covers the value of a query
// parameter that holds a credential in a URL in free text, which is hidden
// whatever its length, while the other parameters stay visible.
func TestMasker_StringRedactsQueryCredentials(t *testing.T) {
	m := New(nil, nil)
	tests := []struct {
		name, in, want string
	}{
		{"jdbc", `jdbc:postgresql://db/app?user=a&password=b`, `jdbc:postgresql://db/app?user=a&password=<redacted>`},
		{"each key", `https://h/?pass=1&passwd=2&pwd=3&token=4&access_token=5&secret=6&api_key=7&apikey=8&session_token=9`,
			`https://h/?pass=<redacted>&passwd=<redacted>&pwd=<redacted>&token=<redacted>&access_token=<redacted>&secret=<redacted>&api_key=<redacted>&apikey=<redacted>&session_token=<redacted>`},
		{"case-insensitive", `https://h/x?Token=abc&API_KEY=def`, `https://h/x?Token=<redacted>&API_KEY=<redacted>`},
		{"other params", `GET https://api.example.com/users?page=2&q=token&sort=pass`, `GET https://api.example.com/users?page=2&q=token&sort=pass`},
		{"fragment", `https://h/?token=abc#token=frag`, `https://h/?token=<redacted>#token=<redacted>`},
		{"oauth implicit flow", `redirect to https://app/cb#access_token=at&token_type=bearer&id_token=it&state=s`, `redirect to https://app/cb#access_token=<redacted>&token_type=bearer&id_token=<redacted>&state=s`},
		{"fragment without parameters", `https://github.com/o/r/issues/1#issuecomment-2 and #3`, `https://github.com/o/r/issues/1#issuecomment-2 and #3`},
		{"json ampersand", `{"next":"https://x/?user=a\u0026password=b\u0026page=2"}`, `{"next":"https://x/?user=a\u0026password=<redacted>\u0026page=2"}`},
		{"html ampersand", `<a href="https://x/?user=a&amp;password=b&amp;page=2">`, `<a href="https://x/?user=a&amp;password=<redacted>&amp;page=2">`},
		{"added keys", `https://h/?client_secret=1&refresh_token=2&X-Amz-Security-Token=3&X-Amz-Signature=4&X-Goog-Signature=5&sig=6&key=7&sv=2022`,
			`https://h/?client_secret=<redacted>&refresh_token=<redacted>&X-Amz-Security-Token=<redacted>&X-Amz-Signature=<redacted>&X-Goog-Signature=<redacted>&sig=<redacted>&key=7&sv=2022`},
		{"semicolon parameters", `jdbc:sqlserver://h;password=x`, `jdbc:sqlserver://h;password=x`},
		{"in quotes", `open "mongodb://h/db?authSource=admin&password=p%40ss%26w": refused`, `open "mongodb://h/db?authSource=admin&password=<redacted>": refused`},
		{"key=value", `level=error url=https://h/?token=t0k&x=1 err=refused`, `level=error url=https://h/?token=<redacted>&x=1 err=refused`},
		{"empty value", `https://h/?token=&page=1`, `https://h/?token=&page=1`},
		{"no value", `https://h/?token&page=1`, `https://h/?token&page=1`},
		{"not a url", `see /users?token=abc and why? token=abc`, `see /users?token=abc and why? token=abc`},
		{"with user info", `postgres://app:pw@db/main?sslmode=disable&password=pw`, `postgres://app:<redacted>@db/main?sslmode=disable&password=<redacted>`},
		{"several urls", `https://a/?token=1 then https://b/?apikey=2`, `https://a/?token=<redacted> then https://b/?apikey=<redacted>`},
		{"question in text after a url", `is https://h/x up? token=abc`, `is https://h/x up? token=abc`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.String(tt.in); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := m.String(m.String(tt.in)); got != tt.want {
				t.Errorf("String twice = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMasker_MapRedactsQueryCredentials covers a dsn or url value with a
// credential in its query, which Map hides as String does, along with the
// password of its user info.
func TestMasker_MapRedactsQueryCredentials(t *testing.T) {
	m := New(nil, nil)
	got := m.Map(map[string]any{
		"dsn":  "postgres://app:pw@db/main?sslmode=disable&password=pw",
		"conn": map[string]string{"url": "https://h/?token=t&page=1"},
	})
	want := map[string]any{
		"dsn":  "postgres://app:<redacted>@db/main?sslmode=disable&password=<redacted>",
		"conn": map[string]any{"url": "https://h/?token=<redacted>&page=1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Map() = %#v, want %#v", got, want)
	}
}

// TestMasker_StringRedactsQueryCredentialsInJSON covers a URL in a value
// encoding/json wrote, which writes each & as \u0026, as a Go server's body
// and the value of a false condition are.
func TestMasker_StringRedactsQueryCredentialsInJSON(t *testing.T) {
	js, err := json.Marshal(map[string]string{"next": "https://x/?user=a&password=b"})
	if err != nil {
		t.Fatal(err)
	}
	got := New(nil, nil).String(string(js))
	if strings.Contains(got, "password=b") || !strings.Contains(got, `password=<redacted>"`) {
		t.Errorf("String(%s) = %s", js, got)
	}
}

// TestMasker_SecretInURLKeepsItsName covers a declared secret that stands in
// a URL: it is replaced whole with its label before the URL is scanned, so
// its name is kept, a quote it holds does not cut it, and the credentials of
// the URL around it are still hidden.
func TestMasker_SecretInURLKeepsItsName(t *testing.T) {
	m := New([]string{"TOKEN", "USER", "HOST", "PASS"}, map[string]string{
		"TOKEN": `e2e-s3cr"et\v`,
		"USER":  "app-user",
		"HOST":  "db.internal",
		"PASS":  "long-password",
	})
	tests := []struct {
		name, in, want string
	}{
		{"query value", `GET http://h:1/?token=e2e-s3cr"et\v`, `GET http://h:1/?token=<secret:TOKEN>`},
		{"go quoted", fmt.Sprintf("Get %q: refused", `http://h:1/?token=e2e-s3cr"et\v`), `Get "http://h:1/?token=<secret:TOKEN>": refused`},
		{"query value then a credential", `http://h/?token=e2e-s3cr"et\v&password=pw`, `http://h/?token=<secret:TOKEN>&password=<redacted>`},
		{"user", `postgres://app-user:pw@db/main`, `postgres://<secret:USER>:<redacted>@db/main`},
		{"host before a query", `https://db.internal/x?password=pw`, `https://<secret:HOST>/x?password=<redacted>`},
		{"password", `postgres://app:long-password@db/main`, `postgres://app:<secret:PASS>@db/main`},
		{"password and more", `postgres://app:long-password2@db/main`, `postgres://app:<redacted>@db/main`},
		{"angle brackets around a url", `see <https://h/?token=abc>`, `see <https://h/?token=<redacted>>`},
		{"secret then more in a value", `http://h/?token=long-passwordTAIL&x=1`, `http://h/?token=<redacted>&x=1`},
		{"secret inside a value", `http://h/?token=HEADlong-passwordTAIL`, `http://h/?token=<redacted>`},
		// A URL cannot hold a < as it is, so the URL ends there and what
		// follows is text around it.
		{"angle brackets in a value", `http://h/?token=a<b>c&x=1`, `http://h/?token=<redacted><b>c&x=1`},
		{"secret then a tag", `<url>http://h/?token=long-passwordTAIL</url>`, `<url>http://h/?token=<redacted></url>`},
		{"label then a tag", `<url>http://h/?token=long-password</url>`, `<url>http://h/?token=<secret:PASS></url>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.String(tt.in); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := m.String(m.String(tt.in)); got != tt.want {
				t.Errorf("String twice = %q, want %q", got, tt.want)
			}
		})
	}

	if got := m.Map(map[string]any{"url": "https://h/x?token=Xlong-passwordY"}); got["url"] != "https://h/x?token=<redacted>" {
		t.Errorf("Map url = %v", got["url"])
	}
	if got := m.Map(m.Map(map[string]any{"url": "https://h/x?token=Xlong-passwordY"})); got["url"] != "https://h/x?token=<redacted>" {
		t.Errorf("Map url twice = %v", got["url"])
	}
	got := m.Map(map[string]any{"dsn": "postgres://app-user:pw@db.internal/main?password=x"})
	if want := "postgres://<secret:USER>:<redacted>@<secret:HOST>/main?password=<redacted>"; got["dsn"] != want {
		t.Errorf("Map dsn = %v, want %v", got["dsn"], want)
	}
}

// TestMasker_QueryCredentialsInMarkup covers a URL in XML or HTML, whose
// value ends at the tag after it, so that the markup around it stays.
func TestMasker_QueryCredentialsInMarkup(t *testing.T) {
	m := New(nil, nil)
	tests := []struct {
		name, in, want string
	}{
		{"xml element", `<url>https://h/?token=abc</url>`, `<url>https://h/?token=<redacted></url>`},
		{"minified s3 xml",
			`<R><Location>https://b.s3.amazonaws.com/k?X-Amz-Credential=AK%2F1&X-Amz-Signature=f00d&X-Amz-Expires=60</Location><Next>https://b.s3.amazonaws.com/n?X-Amz-Security-Token=tok&a=1</Next><Key>k&amp;password=visible-text</Key></R>`,
			`<R><Location>https://b.s3.amazonaws.com/k?X-Amz-Credential=AK%2F1&X-Amz-Signature=<redacted>&X-Amz-Expires=60</Location><Next>https://b.s3.amazonaws.com/n?X-Amz-Security-Token=<redacted>&a=1</Next><Key>k&amp;password=visible-text</Key></R>`},
		{"html attribute", `<a href="https://h/?a=1&amp;token=abc">next</a>`, `<a href="https://h/?a=1&amp;token=<redacted>">next</a>`},
		{"html text", `<p>https://h/?token=abc</p>`, `<p>https://h/?token=<redacted></p>`},
		{"angle brackets around a url", `see <https://h/?token=abc> now`, `see <https://h/?token=<redacted>> now`},
		{"a > in a value not in brackets", `see https://h/?token=a>b now`, `see https://h/?token=<redacted> now`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.String(tt.in); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := m.String(m.String(tt.in)); got != tt.want {
				t.Errorf("String twice = %q, want %q", got, tt.want)
			}
		})
	}
}
