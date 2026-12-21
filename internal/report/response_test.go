package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/mask"
)

func TestReport_BaselineResponses(t *testing.T) {
	r := &Report{Jobs: []Job{
		{ID: "j", Steps: []Step{
			{ID: "s", Response: map[string]any{"n": 1.0}},
			{ID: "none"},
			{ID: "s", Response: map[string]any{"n": 2.0}},
		}},
	}}
	s := r.BaselineResponses("j")
	if got := s.Next("s"); got == nil || got.Response["n"] != 1.0 {
		t.Errorf("first Next(s) = %v, want n 1", got)
	}
	if got := s.Next("s"); got == nil || got.Response["n"] != 2.0 {
		t.Errorf("second Next(s) = %v, want n 2", got)
	}
	// A step that recorded no response keeps its place.
	if got := s.Next("none"); got == nil || got.Response != nil {
		t.Errorf("Next(none) = %v, want the step with no response", got)
	}
	for _, id := range []string{"s", "none", ""} {
		if got := s.Next(id); got != nil {
			t.Errorf("Next(%q) = %v, want nil", id, got)
		}
	}
	if r.BaselineResponses("other") != nil || (*Report)(nil).BaselineResponses("j") != nil {
		t.Error("BaselineResponses of no job is not nil")
	}
	if !r.HasResponses() || (&Report{Jobs: []Job{{Steps: []Step{{ID: "a"}}}}}).HasResponses() {
		t.Error("HasResponses() is wrong")
	}
}

func TestReport_DropResponses(t *testing.T) {
	r := &Report{Jobs: []Job{{Steps: []Step{{Response: map[string]any{"a": 1}, Volatile: []string{"res.a"}}}}}}
	r.DropResponses()
	if st := r.Jobs[0].Steps[0]; st.Response != nil || st.Volatile != nil {
		t.Errorf("step = %+v, want no response", st)
	}
}

func TestReport_Mask_Response(t *testing.T) {
	m := mask.New([]string{"KEY"}, map[string]string{"KEY": "hidden-value"})
	r := &Report{Jobs: []Job{{Steps: []Step{{Response: map[string]any{"body": map[string]any{"token": "hidden-value"}}}}}}}
	r.Mask(m)
	var b strings.Builder
	if err := r.WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "hidden-value") {
		t.Errorf("report = %s, want the secret masked", b.String())
	}
}

func TestReport_WriteJSON_EmptyResponse(t *testing.T) {
	r := &Report{Jobs: []Job{{Steps: []Step{{ID: "a", Response: map[string]any{}}, {ID: "b"}}}}}
	var b strings.Builder
	if err := r.WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(b.String(), `"response"`); n != 1 {
		t.Errorf("report = %s, want the empty response kept and no other", b.String())
	}
}

func TestRead_LargeWholeNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	if err := os.WriteFile(path, []byte(`{"started_at":"2026-01-01T00:00:00Z","jobs":[{"id":"j","steps":[{"id":"s","response":{"json":{"id":9007199254740993}}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := ReadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(r.Jobs[0].Steps[0].Response["json"].(map[string]any)["id"])
	if got != "9007199254740993" {
		t.Errorf("id = %s, want it as written", got)
	}
}

func TestReadBaseline_MoreAfterReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	if err := os.WriteFile(path, []byte(`{"started_at":"2026-01-01T00:00:00Z"} garbage`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBaseline(path); err == nil {
		t.Error("ReadBaseline accepted a report with more after it")
	}
}
