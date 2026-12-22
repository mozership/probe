package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/mozership/probe/internal/difference"
	"github.com/mozership/probe/internal/jsonutil"
	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/report"
)

func TestCompareResponses(t *testing.T) {
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "get", Response: map[string]any{"code": 200.0, "body": map[string]any{"admin": false, "id": "a1"}}, Volatile: []string{"res.body.id"}},
		{ID: "same", Response: map[string]any{"code": 0.0}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "get", Response: map[string]any{"code": 200, "body": map[string]any{"admin": true, "id": "b2"}}},
		{ID: "same", Response: map[string]any{"code": 0}},
		{ID: "added", Response: map[string]any{"code": 0}},
		{ID: "hidden"},
	}}
	compareResponses(jr, base, nil, nil)
	want := []difference.Difference{{Path: "res.body.admin", Change: "changed from false to true"}}
	if st := jr.StepResults[0]; !st.Compared || !slices.Equal(st.Differences, want) {
		t.Errorf("get: compared %t, differences %v, want %v", st.Compared, st.Differences, want)
	}
	if st := jr.StepResults[1]; !st.Compared || len(st.Differences) != 0 {
		t.Errorf("same: compared %t, differences %v, want none", st.Compared, st.Differences)
	}
	// A step the baseline has none of, and one with no response, are not
	// compared.
	for _, st := range jr.StepResults[2:] {
		if st.Compared {
			t.Errorf("%s: compared, want not", st.ID)
		}
	}
}

func TestCompareResponses_Prior(t *testing.T) {
	prior := outcome.New()
	prior.Jobs["j"] = &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"pid": 1, "stdout": "hi"}},
		{ID: "s", Response: map[string]any{"pid": 3, "stdout": "a"}},
	}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"pid": 2, "stdout": "hi"}},
		{ID: "s", Response: map[string]any{"pid": 3, "stdout": "b"}},
	}}
	compareResponses(jr, nil, prior, nil)
	// The entries of an iteration, of one id, are matched in order.
	if got := jr.StepResults[0].Volatile; !slices.Equal(got, []string{"res.pid"}) {
		t.Errorf("volatile of the first = %v, want [res.pid]", got)
	}
	if got := jr.StepResults[1].Volatile; !slices.Equal(got, []string{"res.stdout"}) {
		t.Errorf("volatile of the second = %v, want [res.stdout]", got)
	}
	if jr.StepResults[0].Compared {
		t.Error("compared with no baseline")
	}
}

func TestResponsesDiffer(t *testing.T) {
	rs := outcome.New()
	rs.Jobs["a"] = &outcome.Job{StepResults: []outcome.Step{{Compared: true}}}
	if responsesDiffer(rs) {
		t.Error("responsesDiffer() = true with no difference")
	}
	rs.Jobs["b"] = &outcome.Job{StepResults: []outcome.Step{{Compared: true, Differences: []difference.Difference{{Path: "res.code"}}}}}
	if !responsesDiffer(rs) {
		t.Error("responsesDiffer() = false with a difference")
	}
}

func TestStep_keptResponse(t *testing.T) {
	res := map[string]any{"code": 0}
	hidden := map[string]any{"dump": false, "k": "v"}
	for _, tt := range []struct {
		name string
		cfg  Config
		res  map[string]any
		want bool
	}{
		{"neither recorded nor compared", Config{}, res, false},
		{"recorded", Config{Record: true}, res, true},
		{"compared", Config{Baseline: &report.Report{}}, res, true},
		{"kept out of the output", Config{Record: true}, hidden, false},
	} {
		st := &stepRun{ctx: StepContext{Res: tt.res}}
		jCtx := &JobContext{runEnv: &runEnv{Config: tt.cfg}}
		if got := st.keptResponse(jCtx) != nil; got != tt.want {
			t.Errorf("%s: kept %t, want %t", tt.name, got, tt.want)
		}
	}
}

func TestCompareResponses_Masked(t *testing.T) {
	// A secret, long or short, is told by no difference: the responses are
	// compared masked, as the baseline recorded them.
	long := "s3cr3t-" + strings.Repeat("x", 80)
	m := mask.New([]string{"LONG", "PIN"}, map[string]string{"LONG": long, "PIN": "1234"})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: m.Map(map[string]any{"token": "old", "pin": "0000"})},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"token": long, "pin": "1234"}},
	}}
	compareResponses(jr, base, nil, m)
	for _, d := range jr.StepResults[0].Differences {
		if strings.Contains(d.Change, "s3cr3t") || strings.Contains(d.Change, "1234") {
			t.Errorf("difference %+v tells a secret", d)
		}
	}
	if len(jr.StepResults[0].Differences) != 2 {
		t.Errorf("differences = %v, want token and pin changed", jr.StepResults[0].Differences)
	}
}

func TestCompareResponses_IterationPlaces(t *testing.T) {
	// The first entry of an iteration recorded no response, as when its
	// action failed; the second is matched with the second still.
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s"},
		{ID: "s", Response: map[string]any{"n": 2.0}},
	}}}}
	prior := outcome.New()
	prior.Jobs["j"] = &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s"},
		{ID: "s", Response: map[string]any{"n": 2}},
	}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"n": 1}},
		{ID: "s", Response: map[string]any{"n": 2}},
	}}
	compareResponses(jr, base, prior, nil)
	if st := jr.StepResults[0]; st.Compared || st.Volatile != nil {
		t.Errorf("first: compared %t, volatile %v, want neither", st.Compared, st.Volatile)
	}
	if st := jr.StepResults[1]; !st.Compared || len(st.Differences) != 0 || st.Volatile != nil {
		t.Errorf("second: compared %t, differences %v, volatile %v, want as the baseline's", st.Compared, st.Differences, st.Volatile)
	}
}

func TestCompareResponses_NotJSON(t *testing.T) {
	// A value JSON cannot hold is compared as the report records it, and
	// the rest of the response as it is.
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: jsonSafeMap(map[string]any{"code": 200.0, "x": math.NaN()})},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"code": int64(200), "x": math.NaN()}},
	}}
	compareResponses(jr, base, nil, nil)
	if st := jr.StepResults[0]; !st.Compared || len(st.Differences) != 0 {
		t.Errorf("compared %t, differences %v, want as the baseline's", st.Compared, st.Differences)
	}
}

func TestCompareAllResponses_LaterCredential(t *testing.T) {
	// A credential the masker learns after the job was compared is masked
	// in what the comparison of the whole run tells.
	token := "tok-" + strings.Repeat("y", 80)
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"token": "<redacted>"}},
	}}}}
	rs := outcome.New()
	rs.Jobs["j"] = &outcome.Job{JobID: "j", StepResults: []outcome.Step{{ID: "s", Response: map[string]any{"token": token}}}}
	m := mask.New(nil, nil)
	compareResponses(rs.Jobs["j"], base, nil, m)
	if len(rs.Jobs["j"].StepResults[0].Differences) == 0 {
		t.Fatal("no difference before the credential is known")
	}
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer " + token}})
	compareAllResponses(rs, base, nil, m)
	if d := rs.Jobs["j"].StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none once the credential is masked", d)
	}
}

func TestBuildStepReport_Baseline(t *testing.T) {
	t.Setenv("TOKEN", "s3cr3t-value")
	m := mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": "s3cr3t-value"})
	got := buildStepReport(outcome.Step{
		Status:      outcome.StatusSuccess,
		Response:    map[string]any{"code": 200},
		Volatile:    []string{"res.body.s3cr3t-value"},
		Compared:    true,
		Differences: []difference.Difference{{Path: "res.body.token", Change: `changed from "s3cr3t-value" to "x"`}},
	}, m)
	if got.Baseline == nil || len(got.Baseline.Differences) != 1 {
		t.Fatalf("baseline = %+v, want one difference", got.Baseline)
	}
	if d := got.Baseline.Differences[0]; strings.Contains(d.Change, "s3cr3t-value") || strings.Contains(got.Volatile[0], "s3cr3t-value") {
		t.Errorf("step = %+v, want the secret masked", got)
	}
	// A step compared with no difference says it was compared.
	same := buildStepReport(outcome.Step{Status: outcome.StatusSuccess, Compared: true}, m)
	if same.Baseline == nil || len(same.Baseline.Differences) != 0 {
		t.Errorf("baseline = %+v, want compared with none", same.Baseline)
	}
	if none := buildStepReport(outcome.Step{Status: outcome.StatusSuccess}, m); none.Baseline != nil {
		t.Errorf("baseline = %+v, want nil", none.Baseline)
	}
}

func TestCompareResponses_BaselineMaskedAgain(t *testing.T) {
	// A baseline recorded before the run knew a credential is masked with
	// what this run knows, so no part of the credential is told.
	token := "tok-" + strings.Repeat("z", 80)
	m := mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": token})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"body": map[string]any{"token": token}}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"body": map[string]any{"token": token}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestCompareResponses_SecretKey(t *testing.T) {
	// A secret that is a key below the top is masked, as recorded.
	key := "key-" + strings.Repeat("k", 40)
	m := mask.New([]string{"KEY"}, map[string]string{"KEY": key})
	res := map[string]any{"json": map[string]any{key: 1.0}}
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: m.Response(res)},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{key: 2.0}}},
	}}
	compareResponses(jr, base, nil, m)
	d := jr.StepResults[0].Differences
	if len(d) != 1 || strings.Contains(d[0].Path, "key-") {
		t.Errorf("differences = %v, want one at the masked key", d)
	}
}

func TestRecorded_StdoutRead(t *testing.T) {
	// stdout that res.json is read from is left out before it is masked: a
	// secret is masked otherwise in its text than in res.json.
	m := mask.New([]string{"PASS"}, map[string]string{"PASS": "hunter22"})
	compact := map[string]any{"stdout": `{"password":"hunter22"}`, "json": map[string]any{"password": "hunter22"}}
	spaced := map[string]any{"stdout": "{\n  \"password\": \"hunter22\"\n}", "json": map[string]any{"password": "hunter22"}}
	a, b := recorded(compact, m), recorded(spaced, m)
	if _, ok := a["stdout"]; ok {
		t.Errorf("recorded = %v, want stdout left out", a)
	}
	if d := difference.Find(a, b, nil); len(d) != 0 {
		t.Errorf("differences = %v, want none for stdout reformatted", d)
	}
	other := map[string]any{"stdout": "done", "json": nil}
	if _, ok := recorded(other, m)["stdout"]; !ok {
		t.Error("stdout that is not res.json is left out")
	}
}

func TestCompareResponses_VolatileUnderSecretKey(t *testing.T) {
	// A place the baseline recorded as volatile names a key this run hides:
	// it names it hidden too, and is left out still.
	key := "keyname" + strings.Repeat("k", 20)
	m := mask.New([]string{"KEY"}, map[string]string{"KEY": key})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{key: map[string]any{"at": 1.0}}}, Volatile: []string{"res.json." + key + ".at"}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{key: map[string]any{"at": 2.0}}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestCompareResponses_StdoutReadInBaseline(t *testing.T) {
	// A baseline that kept the stdout res.json is read from is compared
	// without it, as a response is recorded now.
	out := `{"a":1}`
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"stdout": out, "json": map[string]any{"a": 1.0}}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"stdout": out, "json": map[string]any{"a": 1.0}}},
	}}
	compareResponses(jr, base, nil, nil)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestCompareResponses_VolatileUnderCollidingKeys(t *testing.T) {
	// Two keys hidden as the same: the volatile place under the second is
	// left out under the key it was kept apart as.
	a, b := "tok-"+strings.Repeat("a", 20), "tok-"+strings.Repeat("b", 20)
	m := mask.New(nil, nil)
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer " + a}})
	m.Learn(map[string]any{"headers": map[string]any{"Authorization": "Bearer " + b}})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{a: map[string]any{"at": 1.0}, b: map[string]any{"at": 2.0}}},
			Volatile: []string{`res.json["` + b + `"].at`}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{a: map[string]any{"at": 1.0}, b: map[string]any{"at": 3.0}}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
	// The volatile value turned smaller than the other: each key is still
	// hidden as it was.
	jr = &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"json": map[string]any{a: map[string]any{"at": 1.0}, b: map[string]any{"at": 0.0}}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none once the values change order", d)
	}
}

func TestWithoutStdoutRead_WholeNumbers(t *testing.T) {
	// res.json an action returned holds whole numbers as int64, and stdout
	// reads them as float64: they are the same JSON.
	res := map[string]any{"stdout": `{"n":1,"xs":[2]}`, "json": map[string]any{"n": int64(1), "xs": []any{int64(2)}}}
	if _, ok := withoutStdoutRead(res)["stdout"]; ok {
		t.Error("stdout read as res.json is kept")
	}
	res["json"] = map[string]any{"n": int64(2)}
	if _, ok := withoutStdoutRead(res)["stdout"]; !ok {
		t.Error("stdout that is not res.json is left out")
	}
}

func TestCompareResponses_CollidingKeysRotated(t *testing.T) {
	// The credentials the keys are changed, and which is hidden as #2 with
	// them: the keys hidden as the same are not compared.
	learn := func(tokens ...string) *mask.Masker {
		m := mask.New(nil, nil)
		m.LearnValues(tokens)
		return m
	}
	a, b := "tok-"+strings.Repeat("a", 20), "tok-"+strings.Repeat("b", 20)
	old := learn(a, b)
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: old.Response(map[string]any{"json": map[string]any{a: "reader", b: "writer", "n": 1.0}})},
	}}}}
	for i := range 20 {
		c, d := fmt.Sprintf("tok-%020d", i), fmt.Sprintf("tok-x%019d", i)
		jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
			{ID: "s", Response: map[string]any{"json": map[string]any{c: "reader", d: "writer", "n": 2.0}}},
		}}
		compareResponses(jr, base, nil, learn(c, d))
		if d := jr.StepResults[0].Differences; len(d) != 1 || d[0].Path != "res.json.n" {
			t.Fatalf("differences = %v, want res.json.n alone", d)
		}
	}
}

func TestWithoutStdoutRead_NegativeZero(t *testing.T) {
	res := map[string]any{"stdout": `{"n":-0}`, "json": map[string]any{"n": int64(0)}}
	if _, ok := withoutStdoutRead(res)["stdout"]; ok {
		t.Error("stdout read as res.json, -0 as 0, is kept")
	}
}

func TestCompareResponses_BaselineKeptStdout(t *testing.T) {
	// A baseline kept the stdout its res.json was read from, a secret
	// hidden in each its own way: the stdout is not compared.
	m := mask.New([]string{"PASS"}, map[string]string{"PASS": "hunter22"})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"password":"<secret:PASS>"}`, "json": map[string]any{"password": "<redacted>"}}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"password":"hunter22"}`, "json": map[string]any{"password": "hunter22"}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestCompareResponses_StdoutChangedWithJSONGiven(t *testing.T) {
	// An action gave res.json of its own: a stdout that is no longer what
	// it reads as is compared.
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: responseForm(map[string]any{"stdout": `{"a":1}`, "json": map[string]any{"a": int64(1)}})},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"stdout": "oops", "json": map[string]any{"a": int64(1)}}},
	}}
	compareResponses(jr, base, nil, nil)
	if d := jr.StepResults[0].Differences; len(d) != 1 || d[0].Path != "res.stdout" {
		t.Errorf("differences = %v, want res.stdout", d)
	}
	// And the other way.
	base.Jobs[0].Steps[0].Response = map[string]any{"stdout": "oops", "json": map[string]any{"a": 1.0}}
	jr.StepResults[0] = outcome.Step{ID: "s", Response: map[string]any{"stdout": `{"a":1}`, "json": map[string]any{"a": int64(1)}}}
	compareResponses(jr, base, nil, nil)
	if d := jr.StepResults[0].Differences; len(d) != 1 || d[0].Path != "res.stdout" {
		t.Errorf("differences = %v, want res.stdout", d)
	}
}

func TestRecorded_TypedContainers(t *testing.T) {
	// Values an action returned in types of its own are hidden as any.
	token := "tok-" + strings.Repeat("t", 20)
	m := mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": token})
	res := map[string]any{
		"json":    map[string]any{"items": []map[string]any{{"token": token, token: 1}}},
		"headers": map[string][]string{"Authorization": {"Bearer " + token}},
	}
	got, _ := json.Marshal(recorded(res, m))
	if strings.Contains(string(got), "tok-") {
		t.Errorf("recorded = %s, want the token hidden", got)
	}
}

func TestRecorded_NumberTooLarge(t *testing.T) {
	// A number no float64 holds does not keep the values beside it from
	// being hidden.
	token := "tok-" + strings.Repeat("t", 20)
	m := mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": token})
	res := map[string]any{"json": map[string]any{"big": json.Number("1e400"), "items": []map[string]any{{"token": token}}}}
	got, _ := json.Marshal(recorded(res, m))
	if strings.Contains(string(got), "tok-") || !strings.Contains(string(got), "1e400") {
		t.Errorf("recorded = %s, want the token hidden and the number kept", got)
	}
}

func TestCompareResponses_BaselineKeptStdoutNumericSecret(t *testing.T) {
	// A short numeric secret, hidden in res.json and not in stdout.
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "123"})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"pin":123}`, "json": map[string]any{"pin": "<secret:PIN>"}}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"pin":123}`, "json": map[string]any{"pin": int64(123)}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestCompareResponses_BaselineKeptStdoutSecretKey(t *testing.T) {
	// A short secret that is a key, hidden in res.json and not in stdout.
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "123"})
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"123":"v"}`, "json": map[string]any{"<secret:PIN>": "v"}}},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{
		{ID: "s", Response: map[string]any{"stdout": `{"123":"v"}`, "json": map[string]any{"123": "v"}}},
	}}
	compareResponses(jr, base, nil, m)
	if d := jr.StepResults[0].Differences; len(d) != 0 {
		t.Errorf("differences = %v, want none", d)
	}
}

func TestRecorded_NumericSecret(t *testing.T) {
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "123456"})
	got, _ := json.Marshal(recorded(map[string]any{"json": []any{int64(123456)}}, m))
	if strings.Contains(string(got), "123456") {
		t.Errorf("recorded = %s, want the numeric secret hidden", got)
	}
}

func TestRecorded_NumericSecretPast2To53(t *testing.T) {
	for _, tt := range []struct {
		secret string
		v      any
	}{
		{"9007199254740993", int64(9007199254740993)},
		{"10000000000000002048", uint64(10000000000000002048)},
		{"-9007199254740995", int64(-9007199254740995)},
	} {
		m := mask.New([]string{"PIN"}, map[string]string{"PIN": tt.secret})
		got, _ := json.Marshal(recorded(map[string]any{"json": map[string]any{"pin": tt.v, "n": int64(5)}}, m))
		if strings.Contains(string(got), tt.secret[:10]) || !strings.Contains(string(got), `"n":5`) {
			t.Errorf("recorded = %s, want %s hidden", got, tt.secret)
		}
	}
}

func TestCompareResponses_LargeIDsReadFromText(t *testing.T) {
	// A body and stdout read as ReadActionResult reads them, with numbers
	// as float64: ids past 2^53 that differ by one are told apart.
	read := func(id string) map[string]any {
		text := `{"id":` + id + `}`
		return map[string]any{
			"rawbody": text, "body": jsonutil.Decode(text),
			"stdout": text, "json": jsonutil.Decode(text),
		}
	}
	base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
		{ID: "s", Response: recorded(read("9007199254740992"), nil)},
	}}}}
	jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{{ID: "s", Response: read("9007199254740993")}}}
	compareResponses(jr, base, nil, nil)
	var paths []string
	for _, d := range jr.StepResults[0].Differences {
		paths = append(paths, d.Path)
	}
	if !slices.Equal(paths, []string{"res.body.id", "res.json.id"}) {
		t.Errorf("differences = %v, want res.body.id and res.json.id", jr.StepResults[0].Differences)
	}
}

func TestCompareResponses_NumbersAFloatRounds(t *testing.T) {
	// Numbers a float64 rounds, however written: whole ones past 2^53, past
	// uint64 too, and fractions.
	for _, tt := range [][2]string{
		{"9007199254740992.0", "9007199254740993.0"},
		{"9.007199254740992e15", "9.007199254740993e15"},
		{"100000000000000000000000000000", "100000000000000000000000000001"},
		// Fractions that differ past what a float64 holds.
		{"0.12345678901234567891", "0.12345678901234567892"},
		{"1.2345678901234567891e-5", "1.2345678901234567892e-5"},
		// A float64 reads them the same.
		{"0.1", "0.1000000000000000055511151231257827021181583404541015625"},
		{"1000000000000000100", "1000000000000000128"},
	} {
		read := func(id string) map[string]any {
			text := `{"id":` + id + `}`
			return map[string]any{"rawbody": text, "body": jsonutil.Decode(text)}
		}
		base := &report.Report{Jobs: []report.Job{{ID: "j", Steps: []report.Step{
			{ID: "s", Response: recorded(read(tt[0]), nil)},
		}}}}
		jr := &outcome.Job{JobID: "j", StepResults: []outcome.Step{{ID: "s", Response: read(tt[1])}}}
		compareResponses(jr, base, nil, nil)
		if d := jr.StepResults[0].Differences; len(d) != 1 || d[0].Path != "res.body.id" {
			t.Errorf("%s → %s: differences = %v, want res.body.id", tt[0], tt[1], d)
		}
		// The same number written otherwise is the same.
		jr = &outcome.Job{JobID: "j", StepResults: []outcome.Step{{ID: "s", Response: read(tt[0])}}}
		compareResponses(jr, base, nil, nil)
		if d := jr.StepResults[0].Differences; len(d) != 0 {
			t.Errorf("%s: differences = %v, want none", tt[0], d)
		}
	}
}

func TestWithoutStdoutRead_ExactJSONGiven(t *testing.T) {
	// An action gave res.json exact, and stdout writes the number otherwise.
	res := map[string]any{"stdout": `{"id":1.000000000000000128e18}`, "json": map[string]any{"id": int64(1000000000000000128)}}
	out := withoutStdoutRead(res)
	if _, ok := out["stdout"]; ok {
		t.Errorf("withoutStdoutRead = %v, want stdout left out", out)
	}
	m := mask.New([]string{"ID"}, map[string]string{"ID": "1000000000000000128"})
	got, _ := json.Marshal(recorded(res, m))
	if strings.Contains(string(got), "1000000000000000128") || strings.Contains(string(got), "e18") {
		t.Errorf("recorded = %s, want the secret hidden", got)
	}
}

func TestRecorded_TypedWithNaN(t *testing.T) {
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "123"})
	res := map[string]any{"json": []map[string]any{{"pin": 123, "metric": math.NaN()}}}
	got, _ := json.Marshal(recorded(res, m))
	if strings.Contains(string(got), "123") || !strings.Contains(string(got), "NaN") {
		t.Errorf("recorded = %s, want the secret hidden and NaN kept as text", got)
	}
}

func TestRecorded_RawbodyLeftOut(t *testing.T) {
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "9007199254740993"})
	text := `{"pin":9.007199254740993e15}`
	got, _ := json.Marshal(recorded(map[string]any{"rawbody": text, "body": jsonutil.Decode(text)}, m))
	if strings.Contains(string(got), "rawbody") || strings.Contains(string(got), "9.007") || strings.Contains(string(got), "9007199254740993") {
		t.Errorf("recorded = %s, want rawbody left out and the secret hidden", got)
	}
}

func TestJSONSafe_TypedNested(t *testing.T) {
	// A typed map with NaN beside a typed list JSON can hold: the list is
	// made of the types JSON reads back, for the masker to reach.
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "123"})
	v := map[string]float64{"x": math.NaN()}
	safe := jsonSafe(map[string]any{"a": []map[string]any{{"pin": 123, "t": v}}})
	got, _ := json.Marshal(m.Value(safe))
	if strings.Contains(string(got), "123") {
		t.Errorf("masked = %s, want the secret hidden", got)
	}
	typed := jsonSafe(map[string]map[string]any{"k": {"n": math.NaN(), "l": []map[string]any{{"pin": 123}}}})
	got, _ = json.Marshal(m.Value(typed))
	if strings.Contains(string(got), "123") {
		t.Errorf("masked = %s, want the secret hidden", got)
	}
}

func TestRecorded_FractionalSecret(t *testing.T) {
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "0.1234567890123456789"})
	text := `{"pin":0.1234567890123456789,"n":0.5}`
	got, _ := json.Marshal(recorded(map[string]any{"rawbody": text, "body": jsonutil.Decode(text)}, m))
	if strings.Contains(string(got), "0.12345") || !strings.Contains(string(got), "0.5") {
		t.Errorf("recorded = %s, want the secret hidden", got)
	}
}

func TestRecorded_SecretWithLargeExponent(t *testing.T) {
	m := mask.New([]string{"PIN"}, map[string]string{"PIN": "1.234567890123456789e-101"})
	text := `{"pin":1.234567890123456789e-101}`
	got, _ := json.Marshal(recorded(map[string]any{"rawbody": text, "body": jsonutil.Decode(text)}, m))
	if strings.Contains(string(got), "1.2345") {
		t.Errorf("recorded = %s, want the secret hidden", got)
	}
}
