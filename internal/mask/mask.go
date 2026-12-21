// Package mask hides secret values in everything Probe prints or writes.
package mask

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mozership/probe/internal/jsonutil"
)

// MinLength is the fewest characters a value must have to be masked inside
// other text. A shorter value, such as 1, ok or dev, is as likely to stand
// inside an unrelated word as for itself: replacing it wherever it appears
// mangles the whole output, and the letters missing from the words give it
// away anyway. Such a value is masked only where it is a whole value of a
// request or a response, which neither mangles nor gives away anything. A
// credential header or parameter shown by Map, and the password in a URL
// under dsn or url, are still replaced outright, whatever their length, since
// that depends on their names, not their values.
const MinLength = 4

// Masker hides secret values in everything Probe prints or writes. It starts
// with the secrets the workflow declares and learns the values of credential
// headers as actions are about to send them, so that a token obtained at run
// time is hidden too. A nil Masker hides only credential headers in the maps
// passed to Map, and learns nothing.
type Masker struct {
	mu       sync.RWMutex
	labels   map[string]string // secret value -> what it is replaced with
	replacer *strings.Replacer
	exact    map[string]string // short value -> its label, masked only whole
	tooShort []string          // declared secrets too short to mask in text
	learned  []string          // values Learn registered, once each
	// numeric are the secrets that are numbers, by their values as exact
	// rationals, so that a number of a response is hidden however it is
	// written, such as 1e-1 for a secret 0.1.
	numeric map[string]string
	// gen counts the changes of the replacer and of exact, by which a
	// caller that keeps text masked tells whether it would mask it
	// otherwise now.
	gen uint64
}

// New builds a Masker for the environment variables named in secrets.
// Each value is replaced by <secret:NAME>. A name that is not set, or set to
// an empty string, has nothing to hide and is skipped. A value shorter than
// MinLength is masked only where it is a whole value; TooShort names those
// secrets so that the caller can warn about them.
func New(secrets []string, env map[string]string) *Masker {
	m := &Masker{labels: make(map[string]string), exact: make(map[string]string)}
	seen := make(map[string]bool, len(secrets))
	for _, name := range secrets {
		value := env[name]
		if value != "" && tooShort(value) && !seen[name] {
			m.tooShort = append(m.tooShort, name)
		}
		seen[name] = true
		m.addLocked(value, secretPrefix+name+">")
	}
	m.rebuildLocked()
	return m
}

// TooShort returns the names of the declared secrets whose values are set but
// shorter than MinLength, and so are masked only where they are a whole value,
// once each in the order they were declared. It never returns the values.
func (m *Masker) TooShort() []string {
	if m == nil {
		return nil
	}
	return m.tooShort
}

// Generation is a number that changes whenever the masker learns a value
// that String or Value hides, so that what was masked with it can be kept
// until it does. A nil Masker learns nothing, and its generation is always 0.
func (m *Masker) Generation() uint64 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.gen
}

// tooShort reports whether value has fewer than MinLength characters.
func tooShort(value string) bool {
	return utf8.RuneCountInString(value) < MinLength
}

// addLocked registers a value under the label it is replaced with, along with
// the escaped forms it takes when Go, JSON or a log line quotes it, since a
// secret containing a quote or a backslash would otherwise slip through in
// an error message or a dump. A value shorter than MinLength is kept apart,
// to be masked only where it is a whole value, and reported as not added,
// since the replacer need not change. Callers must hold mu or own m
// exclusively.
func (m *Masker) addLocked(value, label string) bool {
	if value == "" {
		return false
	}
	if r, ok := jsonutil.Rat(value); ok {
		if m.numeric == nil {
			m.numeric = map[string]string{}
		}
		if _, exists := m.numeric[r.RatString()]; !exists {
			m.numeric[r.RatString()] = label
			m.gen++
		}
	}
	if tooShort(value) {
		for _, v := range escapedForms(value) {
			if _, exists := m.exact[v]; !exists {
				m.exact[v] = label
				// What a whole value is masked to changes, though the
				// replacer does not.
				m.gen++
			}
		}
		return false
	}
	added := false
	for _, v := range escapedForms(value) {
		if _, exists := m.labels[v]; exists {
			continue
		}
		m.labels[v] = label
		added = true
	}
	return added
}

// rebuildLocked recompiles the replacer from the registered values. A value
// that contains another is replaced first, or the shorter one would cut it
// apart and leave the rest of it visible.
func (m *Masker) rebuildLocked() {
	m.gen++
	if len(m.labels) == 0 {
		m.replacer = nil
		return
	}
	values := make([]string, 0, len(m.labels))
	for v := range m.labels {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) != len(values[j]) {
			return len(values[i]) > len(values[j])
		}
		return values[i] < values[j]
	})
	oldnew := make([]string, 0, len(values)*2)
	for _, v := range values {
		oldnew = append(oldnew, v, m.labels[v])
	}
	m.replacer = strings.NewReplacer(oldnew...)
}

// escapedForms returns value as written and in the escaped forms it takes
// when Go quotes it, JSON encodes it, a log line escapes its double quotes,
// or a form body percent-encodes it.
// The escapes are also applied on top of each other, because an error that Go
// quoted is often quoted again by the logger that prints it.
func escapedForms(value string) []string {
	escapers := []func(string) string{
		func(s string) string {
			q := strconv.Quote(s)
			return q[1 : len(q)-1]
		},
		func(s string) string {
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(s)
			e := strings.TrimSuffix(b.String(), "\n")
			return e[1 : len(e)-1]
		},
		func(s string) string {
			js, _ := json.Marshal(s)
			return string(js[1 : len(js)-1])
		},
		func(s string) string {
			return strings.ReplaceAll(s, `"`, `\"`)
		},
		// A form body sends each value percent-encoded.
		url.QueryEscape,
	}

	seen := map[string]bool{value: true}
	forms := []string{value}
	layer := []string{value}
	for range 2 {
		var next []string
		for _, f := range layer {
			for _, esc := range escapers {
				e := esc(f)
				if !seen[e] {
					seen[e] = true
					forms = append(forms, e)
					next = append(next, e)
				}
			}
		}
		layer = next
	}
	return forms
}

// String hides every secret value in s, and the credentials of every URL in
// it. The values go first, so that a secret is replaced whole with its label
// and its name is kept, also when it stands in a URL: a scan of the URL
// could otherwise cut it at a quote it holds and leave the rest visible.
func (m *Masker) String(s string) string {
	if m == nil {
		return s
	}
	m.mu.RLock()
	r := m.replacer
	m.mu.RUnlock()
	if r != nil {
		s = r.Replace(s)
	}
	return redactURLPasswords(s)
}

// number returns the label of a value too short to mask inside other text
// when v is a number written as that value, such as 123 parsed from a JSON
// body, and v itself otherwise.
func (m *Masker) number(v any) any {
	if m == nil {
		return v
	}
	forms, ok := numberForms(v)
	if !ok {
		return v
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range forms {
		// A secret long enough to be hidden inside text is a whole number
		// here, which no text holds: it is hidden as one too short is.
		if label, ok := m.exact[f]; ok {
			return label
		}
		if label, ok := m.labels[f]; ok {
			return label
		}
	}
	// A secret that is a number is the same number however either is
	// written.
	if len(m.numeric) > 0 {
		if r, ok := ratOf(v); ok {
			if label, ok := m.numeric[r.RatString()]; ok {
				return label
			}
		}
	}
	return v
}

// ratOf returns the number v exactly.
func ratOf(v any) (*big.Rat, bool) {
	switch n := v.(type) {
	case json.Number:
		return jsonutil.Rat(n.String())
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		// As a float64 is written, which is what a person declares.
		return jsonutil.Rat(strconv.FormatFloat(n, 'g', -1, 64))
	case float32:
		return jsonutil.Rat(strconv.FormatFloat(float64(n), 'g', -1, 32))
	}
	return jsonutil.Rat(fmt.Sprint(v))
}

// leaf hides the secret values in s, a whole value of a request or a
// response. A value too short to mask inside other text is masked here when
// s is that value and nothing else.
func (m *Masker) leaf(s string) string {
	if m == nil {
		return s
	}
	m.mu.RLock()
	label, ok := m.exact[s]
	m.mu.RUnlock()
	if ok {
		return label
	}
	return m.String(s)
}

// Writer wraps w so that secret values are hidden in what is written to it.
// Every caller writes whole messages or lines, so a value is never split
// across two writes. The wrapper consults the masker on each write, so values
// learned later are hidden too.
func (m *Masker) Writer(w io.Writer) io.Writer {
	if m == nil {
		return w
	}
	return &maskingWriter{w: w, m: m}
}

type maskingWriter struct {
	w io.Writer
	m *Masker
}

func (mw *maskingWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(mw.w, mw.m.String(string(p))); err != nil {
		return 0, err
	}
	// Report the input length: the caller wrote all of p, whatever it
	// became on the way out.
	return len(p), nil
}
