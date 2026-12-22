package engine

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/mozership/probe/internal/difference"
	"github.com/mozership/probe/internal/jsonutil"
	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/respath"
)

// compareResponses compares the response of each step of jr, a job whose
// steps are over, with the one base, the baseline, recorded for the step of
// the same id in the job of the same id, and, in a run that records, with
// the one the run made before it, prior, returned: where those differ is
// volatile, and recorded so. Callers hold jr.Mu.
//
// The responses are compared masked with m, as the baseline recorded them:
// a secret is told by no difference, cut or whole, and a place is written
// with its keys masked, as the recorded response has them.
func compareResponses(jr *outcome.Job, base *report.Report, prior *outcome.Run, m *mask.Masker) {
	baseSteps := base.BaselineResponses(jr.JobID)
	priorSteps := priorResponses(prior, jr.JobID)
	for i := range jr.StepResults {
		st := &jr.StepResults[i]
		// Each step takes its place in both, with a response or not, so
		// that the entries of an iteration are matched by where they are.
		p := priorSteps.next(st.ID)
		b := baseSteps.Next(st.ID)
		if st.Response == nil {
			continue
		}
		now, nowSame := recordedKeys(st.Response, m)
		if p != nil {
			// p was recorded as the run that made it ended; it is hidden
			// again with what this run knows.
			st.Volatile = difference.Volatile(m.Response(p), now)
		}
		if b != nil && b.Response != nil {
			st.Compared = true
			// The baseline is masked again, for a credential this run
			// learned that the run recorded did not.
			hidden, place, baseSame := m.ResponseKeys(withoutStdoutRead(b.Response))
			// Keys hidden as the same are not told apart: which is which
			// can change as the credentials do.
			skip := slices.Concat(maskedPlaces(b.Volatile, place), baseSame, nowSame)
			if oneKeptStdout(hidden, now, m) {
				// One kept the stdout its res.json was read from and the
				// other did not, as they were told apart otherwise, such
				// as with a secret hidden in each its own way.
				skip = append(skip, "res.stdout")
			}
			st.Differences = difference.Find(hidden, now, skip)
		}
	}
}

// compareAllResponses compares the responses of every job of rs once the
// run is over, when the masker knows each credential the run came to hold:
// a job compared as it ended could tell a credential a later job learns.
func compareAllResponses(rs *outcome.Run, base *report.Report, prior *outcome.Run, m *mask.Masker) {
	for _, jr := range rs.Jobs {
		jr.Mu.Lock()
		compareResponses(jr, base, prior, m)
		jr.Mu.Unlock()
	}
}

// responsesDiffer reports whether the response of a step of rs differs
// from the one the baseline recorded.
func responsesDiffer(rs *outcome.Run) bool {
	for _, jr := range rs.Jobs {
		jr.Mu.Lock()
		for _, st := range jr.StepResults {
			if len(st.Differences) > 0 {
				jr.Mu.Unlock()
				return true
			}
		}
		jr.Mu.Unlock()
	}
	return false
}

// stepResponses are the responses of the steps of a job of a run, which
// next gives out by the ids of the steps in order.
type stepResponses map[string][]map[string]any

// priorResponses returns the responses of the steps of the job of id in
// rs, the run made before to record; nil when there is none.
func priorResponses(rs *outcome.Run, jobID string) stepResponses {
	if rs == nil {
		return nil
	}
	jr, ok := rs.Jobs[jobID]
	if !ok {
		return nil
	}
	jr.Mu.Lock()
	defer jr.Mu.Unlock()
	out := stepResponses{}
	for _, st := range jr.StepResults {
		// One with no response keeps its place, as nil.
		out[st.ID] = append(out[st.ID], st.Response)
	}
	return out
}

func (s stepResponses) next(id string) map[string]any {
	if len(s[id]) == 0 {
		return nil
	}
	r := s[id][0]
	s[id] = s[id][1:]
	return r
}

// recorded returns res as a run records it and compares it: without the
// stdout that res.json holds read, made safe for JSON, and masked, its keys
// too. Whether stdout is res.json is told before it is masked, as a secret
// is masked otherwise in the text of stdout than in a value of res.json.
func recorded(res map[string]any, m *mask.Masker) map[string]any {
	out, _ := recordedKeys(res, m)
	return out
}

// recordedKeys returns res as recorded returns it, and the places in it of
// the keys hidden as the same.
func recordedKeys(res map[string]any, m *mask.Masker) (map[string]any, []string) {
	out, _, same := m.ResponseKeys(responseForm(res))
	return out, same
}

// responseForm returns res as a run records it before it is hidden:
// without the stdout res.json was read from, made safe for JSON, and held
// in the types JSON reads back, so that a value an action returned in a
// type of its own, such as []map[string]any, is hidden as any other.
func responseForm(res map[string]any) map[string]any {
	res = withoutStdoutRead(res)
	// A JSON body was read with its numbers as float64: it is read again
	// from res.rawbody, the text it was read from, so that a whole number
	// past 2^53 is exact.
	if exact, ok := exactJSON(res["rawbody"]); ok && sameJSON(jsonutil.Decode(res["rawbody"].(string)), res["body"]) {
		res = maps.Clone(res)
		res["body"] = exact
		// The text is left out once the body is read from it: it is not
		// compared, and a secret written in it otherwise than as the
		// body's value, such as 9.007199254740993e15, is not hidden there.
		delete(res, "rawbody")
	}
	safe := jsonSafeMap(res)
	if out, ok := normalJSON(safe).(map[string]any); ok {
		return out
	}
	return safe
}

// withoutStdoutRead returns res without stdout when res.json is stdout
// read as JSON, as ReadActionResult reads it; res itself otherwise.
func withoutStdoutRead(res map[string]any) map[string]any {
	// stdout is res.json read exactly, as an action that gives res.json
	// of its own with whole numbers exact holds it, or read with numbers
	// as float64, as ReadActionResult reads it. In both, res.json is read
	// again from stdout, so that a whole number past 2^53 is exact.
	exact, exactOK := exactJSON(res["stdout"])
	if !exactOK || !sameJSON(exact, res["json"]) {
		read, ok := decodeStdoutJSON(res["stdout"])
		if !ok || !sameJSON(read, res["json"]) {
			return res
		}
	}
	out := maps.Clone(res)
	delete(out, "stdout")
	if exactOK {
		out["json"] = exact
	}
	return out
}

// exactJSON reads v, text that is a JSON object or list and nothing more,
// as normalJSON reads a value back: whole numbers past 2^53 exact.
func exactJSON(v any) (any, bool) {
	s, ok := v.(string)
	if !ok || !jsonutil.LooksLikeJSON(s) {
		return nil, false
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var out any
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF {
		return nil, false
	}
	return numbersRead(out), true
}

// maskedPlaces returns the places paths, which the baseline recorded, as
// they are in its response hidden again, place giving where each went. A
// place that cannot be read is kept as it is.
func maskedPlaces(paths []string, place func([]respath.Part) []respath.Part) []string {
	if len(paths) == 0 {
		return paths
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		parts, ok := respath.Parse(p)
		if !ok {
			out[i] = p
			continue
		}
		out[i] = respath.String(place(parts))
	}
	return out
}

// sameJSON reports whether a and b are the same as JSON: an action's
// res.json is read back with whole numbers as int64 and stdout read with
// them as float64, and -0 is 0.
func sameJSON(a, b any) bool {
	return len(difference.Find(map[string]any{"v": a}, map[string]any{"v": b}, nil)) == 0
}

// oneKeptStdout reports whether one of base and now kept the stdout its
// res.json was read from and the other did not: the stdout that was kept
// reads as that res.json, but for the strings a secret was hidden in, as
// one hidden in the text of stdout is hidden otherwise than in a value.
func oneKeptStdout(base, now map[string]any, m *mask.Masker) bool {
	_, bs := base["stdout"]
	_, ns := now["stdout"]
	switch {
	case bs && !ns:
		return readsAsHidden(base["stdout"], base["json"], m)
	case ns && !bs:
		return readsAsHidden(now["stdout"], now["json"], m)
	}
	return false
}

// readsAsHidden reports whether stdout reads as JSON that is json, hidden
// with m as res.json is, keys too, a string of either that holds a secret
// hidden standing for any.
func readsAsHidden(stdout, json any, m *mask.Masker) bool {
	read, ok := decodeStdoutJSON(stdout)
	if !ok || json == nil {
		return false
	}
	hidden := m.Response(map[string]any{"json": normalJSON(read)})["json"]
	return sameButHidden(hidden, normalJSON(json))
}

func sameButHidden(a, b any) bool {
	// A secret hidden stands for any value, a number too.
	if s, ok := a.(string); ok && mask.Hides(s) {
		return true
	}
	if s, ok := b.(string); ok && mask.Hides(s) {
		return true
	}
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, e := range av {
			f, ok := bv[k]
			if !ok || !sameButHidden(e, f) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !sameButHidden(av[i], bv[i]) {
				return false
			}
		}
		return true
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	}
	return sameJSON(a, b)
}

// normalJSON returns v as JSON reads it back: objects as map[string]any,
// lists as []any and numbers as float64, whatever types v holds them in. A
// number too large for a float64 is held as the text it is written as. v
// is returned as it is when JSON cannot write it.
func normalJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var out any
	if d.Decode(&out) != nil {
		return v
	}
	return numbersRead(out)
}

// numbersRead returns v, read with json.Number, with each number as a
// float64, but a whole one past 2^53 exact: as an int64 or a uint64, or as
// a json.Number of its digits past those, and one too large for a float64
// otherwise as its text.
func numbersRead(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, e := range val {
			val[k] = numbersRead(e)
		}
	case []any:
		for i, e := range val {
			val[i] = numbersRead(e)
		}
	case json.Number:
		// A whole number past 2^53, however it is written, such as
		// 9007199254740993.0 or 1e30, is kept exact, so that it is told
		// apart from its neighbours, and a secret it is is hidden.
		if n, ok := jsonutil.LargeWhole(val.String()); ok {
			switch {
			case n.IsInt64():
				return n.Int64()
			case n.IsUint64():
				return n.Uint64()
			}
			return json.Number(n.String())
		}
		if f, err := val.Float64(); err == nil {
			// A number that is not the decimal of the float64 it reads as,
			// such as 0.1234567890123456789 or the exact decimal of 0.1, is
			// kept as it is written, so that it is told apart from that
			// float64, and a secret it is is hidden.
			if !jsonutil.ShortestFloat(val.String(), f) {
				return val
			}
			return f
		}
		return val.String()
	}
	return v
}
