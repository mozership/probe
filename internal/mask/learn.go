package mask

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mozership/probe/internal/jsonutil"
)

// Learn registers the values of credential headers and parameters found
// anywhere in data, and the password in a database URL, so that they are
// hidden from then on. It is called with an action's parameters
// before the action runs, which is what keeps them out of the action's own
// log records.
func (m *Masker) Learn(data map[string]any) {
	if m == nil || data == nil {
		return
	}
	var found []string
	collectSensitive(data, &found)
	if len(found) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	added := false
	for _, v := range found {
		if v != "" && !slices.Contains(m.learned, v) {
			m.learned = append(m.learned, v)
		}
		if m.addLocked(v, redactedValue) {
			added = true
		}
	}
	if added {
		m.rebuildLocked()
	}
}

// LearnValues hides values as Learn hides those it finds: the credentials
// another run learned, such as the run --record makes unseen before.
func (m *Masker) LearnValues(values []string) {
	if m == nil || len(values) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	added := false
	for _, v := range values {
		if v != "" && !slices.Contains(m.learned, v) {
			m.learned = append(m.learned, v)
		}
		if m.addLocked(v, redactedValue) {
			added = true
		}
	}
	if added {
		m.rebuildLocked()
	}
}

// Learned returns the values Learn registered, in the order it found them,
// so that the run an embedded job is part of can learn them too.
func (m *Masker) Learned() []string {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.learned)
}

func collectSensitive(v any, found *[]string) {
	switch val := v.(type) {
	case map[string]any:
		for k, e := range val {
			collectSensitiveEntry(k, e, found)
		}
	case map[string]string:
		for k, s := range val {
			switch {
			case sensitiveKeys[strings.ToLower(k)]:
				from := len(*found)
				*found = append(*found, s)
				addCredentials(k, found, from)
			case HoldsURL(k):
				*found = append(*found, dsnPassword(s)...)
			}
		}
	case []any:
		for _, e := range val {
			collectSensitive(e, found)
		}
	}
}

// collectSensitiveEntry is collectSensitive for the value e under the key k
// of an object.
func collectSensitiveEntry(k string, e any, found *[]string) {
	if auth, ok := e.(map[string]any); ok && strings.ToLower(k) == basicAuthKey {
		*found = append(*found, basicAuthValues(auth)...)
		// Everything in it but the username is a credential, also
		// under a key the action refuses, such as a mistyped pass:
		// the action logs its parameters before it checks them.
		for ak, av := range auth {
			if strings.ToLower(ak) != "username" {
				collectStrings(av, found)
			}
		}
		return
	}
	if sensitiveKeys[strings.ToLower(k)] {
		from := len(*found)
		collectStrings(e, found)
		addCredentials(k, found, from)
		return
	}
	if dsn, ok := e.(string); ok && HoldsURL(k) {
		*found = append(*found, dsnPassword(dsn)...)
		return
	}
	collectSensitive(e, found)
}

// addCredentials adds the credentials of each value found from from on, the
// values of the header named key, when it is one of authKeys: a token is
// shown on its own as often as in the header, such as in what a response
// or an action's notes say of it, and a value that holds the scheme too
// does not match it there.
func addCredentials(key string, found *[]string, from int) {
	if !authKeys[strings.ToLower(key)] {
		return
	}
	for _, v := range (*found)[from:] {
		if c := credentials(v); c != "" {
			*found = append(*found, c)
		}
	}
}

// credentials returns what follows the scheme in the value of an
// Authorization header, as the token of Bearer <token>, or an empty string
// when the value is not a scheme followed by something else.
func credentials(v string) string {
	scheme, rest, ok := strings.Cut(strings.TrimSpace(v), " ")
	if !ok || scheme == "" || strings.ContainsAny(scheme, "=,\"\t") {
		return ""
	}
	return strings.TrimSpace(rest)
}

// basicAuthValues returns the Authorization header the http action builds from
// auth, and the encoded credentials alone, as they are shown when the header
// is split. A username or password that is a number may reach the action as
// another number, so the header is worked out for each form it may take;
// without a username the action sends nothing.
func basicAuthValues(auth map[string]any) []string {
	usernames, passwords := scalarForms(auth["username"]), scalarForms(auth["password"])
	if len(usernames) == 0 || usernames[0] == "" {
		return nil
	}
	var found []string
	for _, u := range usernames {
		for _, p := range passwords {
			token := base64.StdEncoding.EncodeToString([]byte(u + ":" + p))
			found = append(found, "Basic "+token, token)
		}
	}
	return found
}

// scalarForms returns how a value of a parameter is written, by the workflow
// and by the action that receives it, which differ only for a number: an
// action receives every number as a float64 and gets back an integer when it
// holds one, so 9007199254740993 arrives as 9007199254740992. A missing
// value is written as empty.
func scalarForms(v any) []string {
	if v == nil {
		return []string{""}
	}
	if forms, ok := numberForms(v); ok {
		return forms
	}
	return []string{fmt.Sprint(v)}
}

// numberForms returns a number as written and as an action receives it,
// once when the two are the same, or false when v is not a number.
func numberForms(v any) ([]string, bool) {
	var f float64
	switch n := v.(type) {
	case int:
		f = float64(n)
	case int8:
		f = float64(n)
	case int16:
		f = float64(n)
	case int32:
		f = float64(n)
	case int64:
		f = float64(n)
	case uint:
		f = float64(n)
	case uint8:
		f = float64(n)
	case uint16:
		f = float64(n)
	case uint32:
		f = float64(n)
	case uint64:
		f = float64(n)
	case float32:
		f = float64(n)
	case float64:
		f = n
	case json.Number:
		// Read as it is written, as a report is read back. A whole number
		// past 2^53 is a secret's digits however it is written, which a
		// float64 does not keep.
		if w, ok := jsonutil.LargeWhole(n.String()); ok {
			return []string{w.String(), n.String()}, true
		}
		g, err := n.Float64()
		if err != nil {
			return []string{n.String()}, true
		}
		f = g
	default:
		return nil, false
	}
	written := fmt.Sprint(v)
	if n, ok := v.(float64); ok {
		written = strconv.FormatFloat(n, 'f', -1, 64)
	}
	received := strconv.FormatFloat(f, 'f', -1, 64)
	if f == math.Trunc(f) && f >= math.MinInt64 && f <= math.MaxInt64 {
		received = strconv.FormatInt(int64(f), 10)
	}
	if received == written {
		return []string{written}, true
	}
	return []string{written, received}, true
}

// dsnPassword returns the password in a URL-style DSN, both as written and
// percent-decoded, or nothing when it has none.
func dsnPassword(dsn string) []string {
	_, password, ok := strings.Cut(Userinfo(dsn), ":")
	if !ok || password == "" {
		return nil
	}
	found := []string{password}
	if decoded, err := url.PathUnescape(password); err == nil && decoded != password {
		found = append(found, decoded)
	}
	return found
}

// collectStrings gathers the values a credential header or parameter holds;
// Set-Cookie, for one, can carry several.
func collectStrings(v any, found *[]string) {
	switch val := v.(type) {
	case string:
		*found = append(*found, val)
	// A password written without quotes, such as 123456, is a number in the
	// workflow, and reaches the action as the same digits. A boolean is not
	// learned: hiding every "true" in the output would hide nothing useful.
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		*found = append(*found, fmt.Sprint(val))
		forms, _ := numberForms(val)
		*found = append(*found, forms...)
	case []any:
		for _, e := range val {
			collectStrings(e, found)
		}
	case []string:
		*found = append(*found, val...)
	case map[string]any:
		for _, e := range val {
			collectStrings(e, found)
		}
	case map[string]string:
		for _, e := range val {
			*found = append(*found, e)
		}
	}
}
