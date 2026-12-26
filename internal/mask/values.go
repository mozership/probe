package mask

import (
	"bytes"
	"crypto/sha256"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mozership/probe/internal/respath"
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
	out, _, _ := m.ResponseKeys(res)
	return out
}

// ResponseKeys returns res hidden as Response hides it, a function that
// gives the place in it of a place in res, the keys a place names renamed
// as they were hidden, and the places in it of the keys hidden as the same,
// which one response does not tell apart from another's.
func (m *Masker) ResponseKeys(res map[string]any) (map[string]any, func([]respath.Part) []respath.Part, []string) {
	if res == nil {
		return nil, func(p []respath.Part) []respath.Part { return p }, nil
	}
	out := m.Map(res)
	top := &renamed{keys: map[string]*renamed{}}
	var same []string
	for k, v := range out {
		r := &renamed{to: k}
		out[k] = m.keys(v, r, []respath.Part{respath.Key(k)}, &same)
		top.keys[k] = r
	}
	slices.Sort(same)
	return out, top.place, same
}

// Key returns k, a key of an object in a response, hidden as Response
// hides it: whole, a secret shorter than those hidden within a text too.
func (m *Masker) Key(k string) string {
	return m.leaf(k)
}

// renamed is where the keys of a value went as it was hidden: to is the
// key the value is under, keys the same of the values of an object, by
// their keys before, and items of the items of a list.
type renamed struct {
	to    string
	keys  map[string]*renamed
	items []*renamed
}

// place returns parts, a place in a value, as it is in the value hidden.
// The parts past a key or an item it does not know are kept as they are.
func (r *renamed) place(parts []respath.Part) []respath.Part {
	out := slices.Clone(parts)
	for i, p := range out {
		var next *renamed
		switch {
		case p.List && p.Index < len(r.items):
			next = r.items[p.Index]
		case !p.List && r.keys[p.Key] != nil:
			next = r.keys[p.Key]
			out[i].Key = next.to
		}
		if next == nil {
			break
		}
		r = next
	}
	return out
}

// keys returns v with the keys of its objects hidden, at any depth, and
// tells r where they went. Keys that are hidden as the same, such as two
// credentials learned, are kept apart as the key, then the key and #2, #3
// and so on, past any key the object has hidden already, in the order of
// the digests of the keys they were, which tells nothing of them, so that
// the same response is hidden the same way. Which is which can change with
// the credentials, so their places are added to same.
func (m *Masker) keys(v any, r *renamed, at []respath.Part, same *[]string) any {
	switch val := v.(type) {
	case map[string]any:
		return m.objectKeys(val, r, at, same)
	case []any:
		out := make([]any, len(val))
		r.items = make([]*renamed, len(val))
		for i, e := range val {
			r.items[i] = &renamed{}
			out[i] = m.keys(e, r.items[i], append(slices.Clip(at), respath.Index(i)), same)
		}
		return out
	}
	return v
}

// hiddenEntry is an entry of an object whose key is hidden.
type hiddenEntry struct {
	from string
	v    any
	r    *renamed
	// order is the digest of from, which orders the entries whose keys
	// are hidden as the same.
	order [sha256.Size]byte
}

// objectKeys is keys for an object.
func (m *Masker) objectKeys(val map[string]any, r *renamed, at []respath.Part, same *[]string) map[string]any {
	hidden := make(map[string][]hiddenEntry, len(val))
	for k, e := range val {
		mk := m.Key(k)
		er := &renamed{}
		ev := m.keys(e, er, append(slices.Clip(at), respath.Key(mk)), same)
		hidden[mk] = append(hidden[mk], hiddenEntry{k, ev, er, sha256.Sum256([]byte(k))})
	}
	r.keys = make(map[string]*renamed, len(val))
	out := make(map[string]any, len(val))
	for _, mk := range slices.Sorted(maps.Keys(hidden)) {
		es := hidden[mk]
		sort.Slice(es, func(i, j int) bool { return bytes.Compare(es[i].order[:], es[j].order[:]) < 0 })
		n := 1
		for i, e := range es {
			k := mk
			if i > 0 {
				k, n = freeKey(mk, n, hidden, out)
			}
			out[k] = e.v
			e.r.to = k
			r.keys[e.from] = e.r
			if len(es) > 1 {
				*same = append(*same, respath.String(append(slices.Clip(at), respath.Key(k))))
			}
		}
	}
	return out
}

// freeKey returns key with the first number after n that makes it one that
// neither hidden nor out has, as key#2, and that number.
func freeKey(key string, n int, hidden map[string][]hiddenEntry, out map[string]any) (string, int) {
	for {
		n++
		k := key + "#" + strconv.Itoa(n)
		_, taken := hidden[k]
		_, used := out[k]
		if !taken && !used {
			return k, n
		}
	}
}
