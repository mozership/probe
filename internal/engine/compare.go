package engine

import (
	"maps"
	"slices"

	"github.com/mozership/probe/internal/difference"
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
			if oneKeptStdout(hidden, now) {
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
	out, _, same := m.ResponseKeys(jsonSafeMap(withoutStdoutRead(res)))
	return out, same
}

// withoutStdoutRead returns res without stdout when res.json is stdout
// read as JSON, as ReadActionResult reads it; res itself otherwise.
func withoutStdoutRead(res map[string]any) map[string]any {
	read, ok := decodeStdoutJSON(res["stdout"])
	if !ok || !sameJSON(read, res["json"]) {
		return res
	}
	out := maps.Clone(res)
	delete(out, "stdout")
	return out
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

// oneKeptStdout reports whether one of base and now, both with res.json,
// kept stdout and the other did not.
func oneKeptStdout(base, now map[string]any) bool {
	_, bs := base["stdout"]
	_, ns := now["stdout"]
	_, bj := base["json"]
	_, nj := now["json"]
	return bs != ns && bj && nj && base["json"] != nil && now["json"] != nil
}
