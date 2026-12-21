package engine

import (
	"maps"
	"reflect"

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
		now := recorded(st.Response, m)
		if p != nil {
			st.Volatile = difference.Volatile(recorded(p, m), now)
		}
		if b != nil && b.Response != nil {
			st.Compared = true
			// The baseline is masked again, for a credential this run
			// learned that the run recorded did not.
			st.Differences = difference.Find(m.Response(withoutStdoutRead(b.Response)), now, maskedPlaces(b.Volatile, m))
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
	return m.Response(jsonSafeMap(withoutStdoutRead(res)))
}

// withoutStdoutRead returns res without stdout when res.json is stdout
// read as JSON, as ReadActionResult reads it; res itself otherwise.
func withoutStdoutRead(res map[string]any) map[string]any {
	read, ok := decodeStdoutJSON(res["stdout"])
	if !ok || !reflect.DeepEqual(read, res["json"]) {
		return res
	}
	out := maps.Clone(res)
	delete(out, "stdout")
	return out
}

// maskedPlaces returns the places paths with their keys below the top
// hidden as Response hides them, for the places a baseline recorded to name
// the keys of its response once it is masked again. A place that cannot be
// read is kept as it is.
func maskedPlaces(paths []string, m *mask.Masker) []string {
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
		for j := 1; j < len(parts); j++ {
			if !parts[j].List {
				parts[j].Key = m.Key(parts[j].Key)
			}
		}
		out[i] = respath.String(parts)
	}
	return out
}
