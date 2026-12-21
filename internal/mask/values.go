package mask

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Map returns a copy of a request or response with secret values hidden in
// every string, and the values of credential headers replaced outright. The
// original is left untouched, since tests and outputs still need the real
// values. A nil map stays nil.
func (m *Masker) Map(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = m.keyed(k, v)
	}
	return out
}

// keyed returns v, the value under key in a request or a response, with
// secret values hidden: a credential's outright, and the password of a URL
// under dsn or url whatever its length.
func (m *Masker) keyed(key string, v any) any {
	if sensitiveKeys[strings.ToLower(key)] {
		return redacted(v)
	}
	if s, ok := v.(string); ok && HoldsURL(key) {
		return redactURLPassword(m.leaf(s))
	}
	return m.value(v)
}

// Data returns v, a value a workflow gives on, with secret values and the
// credentials of URLs hidden in every string at any depth, keys too. Unlike
// Map, it hides nothing by the name of a key: the keys are names the
// workflow chose, not those of credential headers. The original is left
// untouched.
func (m *Masker) Data(v any) any {
	switch val := v.(type) {
	case string:
		return m.leaf(val)
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, e := range val {
			out[m.String(k)] = m.Data(e)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(val))
		for k, e := range val {
			out[m.String(k)] = m.leaf(e)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, e := range val {
			out[i] = m.Data(e)
		}
		return out
	case []string:
		out := make([]any, len(val))
		for i, e := range val {
			out[i] = m.leaf(e)
		}
		return out
	default:
		return m.number(v)
	}
}

// redacted returns what a credential v is shown as. A map, such as the
// cookies of a request, keeps its keys, which name the credentials and help
// to tell what was sent, and has its values hidden.
func redacted(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k := range val {
			out[k] = redactedValue
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(val))
		for k := range val {
			out[k] = redactedValue
		}
		return out
	default:
		return redactedValue
	}
}

// Value returns v, a value read out of a request or a response, with secret
// values hidden in every string at any depth, as Map hides them in a whole
// one. The original is left untouched.
func (m *Masker) Value(v any) any {
	return m.value(v)
}

func (m *Masker) value(v any) any {
	switch val := v.(type) {
	case string:
		return m.leaf(val)
	case map[string]any:
		return m.Map(val)
	case map[string]string:
		out := make(map[string]any, len(val))
		for k, s := range val {
			out[k] = m.keyed(k, s)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, e := range val {
			out[i] = m.value(e)
		}
		return out
	case []string:
		out := make([]any, len(val))
		for i, e := range val {
			out[i] = m.leaf(e)
		}
		return out
	default:
		return m.number(v)
	}
}

// Response returns res, a response kept to be recorded or compared, hidden
// as Map hides it, and its keys below the top too, at any depth: a key of a
// response may be a secret, such as a token a response is keyed by. The
// fields of a result, at the top, are names an action chose. The original
// is left untouched.
func (m *Masker) Response(res map[string]any) map[string]any {
	if res == nil {
		return nil
	}
	out := m.Map(res)
	for k, v := range out {
		out[k] = m.keys(v)
	}
	return out
}

// Key returns k, a key of an object in a response, hidden as Response
// hides it: whole, a secret shorter than those hidden within a text too.
func (m *Masker) Key(k string) string {
	return m.leaf(k)
}

// keys returns v with the keys of its objects hidden, at any depth. Keys
// that are hidden as the same, such as two credentials learned, are kept
// apart as the key, then the key and #2, #3 and so on, in the order of
// their values, so that the same response is hidden the same way.
func (m *Masker) keys(v any) any {
	switch val := v.(type) {
	case map[string]any:
		type entry struct {
			v     any
			order string
		}
		hidden := make(map[string][]entry, len(val))
		for k, e := range val {
			mk := m.Key(k)
			ev := m.keys(e)
			hidden[mk] = append(hidden[mk], entry{ev, fmt.Sprintf("%#v", ev)})
		}
		out := make(map[string]any, len(val))
		for mk, es := range hidden {
			sort.Slice(es, func(i, j int) bool { return es[i].order < es[j].order })
			for i, e := range es {
				k := mk
				if i > 0 {
					k = mk + "#" + strconv.Itoa(i+1)
				}
				out[k] = e.v
			}
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, e := range val {
			out[i] = m.keys(e)
		}
		return out
	}
	return v
}
