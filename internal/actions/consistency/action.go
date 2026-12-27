// Package consistency is the consistency action: it checks a history the
// steps of a run recorded, as histories gives it, for an order in which a
// single copy of a model gives every result that was seen. The check is
// that of package consistency, which this package gives a step to.
package consistency

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/mozership/probe/internal/actionspec"
	check "github.com/mozership/probe/internal/consistency"
	"github.com/mozership/probe/internal/duration"
	"github.com/mozership/probe/internal/history"
	"github.com/mozership/probe/internal/kind"
	"github.com/mozership/probe/internal/mapping"
	"github.com/mozership/probe/sdk"
)

// DefaultTimeLimit is how long a check may take when time_limit does not
// say.
const DefaultTimeLimit = time.Minute

// Req is what a step of the action is given.
type Req struct {
	// Model is the model the history is checked against.
	Model string `map:"model"`
	// History is the history, as histories gives it.
	History []any `map:"history"`
	// Initial is the value of the model before any operation.
	Initial any `map:"initial"`
	// TimeLimit is how long the check may take.
	TimeLimit string `map:"time_limit"`
}

type Action struct {
	log hclog.Logger
}

func (a *Action) Run(with map[string]any) (map[string]any, error) {
	start := time.Now()
	// The history is not logged, as it may hold thousands of operations.
	a.log.Debug("received consistency request parameters", "model", with["model"], "time_limit", with["time_limit"])
	res, err := Run(with)
	if err != nil {
		a.log.Error("consistency check failed", "error", err)
		return nil, err
	}
	req := map[string]any{"model": with["model"], "operations": res["operations"]}
	return map[string]any{"req": req, "res": res, "rt": time.Since(start).String(), "status": 0}, nil
}

// Run checks the history with gives against its model, and returns the
// res of a step whose history could have happened in some order. A history
// that could not have, and one the check could not decide in its time, are
// sdk.CheckFailed errors, which fail the step as a test that is false does.
// One that cannot be checked is an error of the action.
func Run(with map[string]any) (map[string]any, error) {
	opts, entries, err := parse(with)
	if err != nil {
		return nil, err
	}
	result, err := check.Check(entries, opts)
	if err != nil {
		return nil, fmt.Errorf("history cannot be checked: %w", err)
	}
	switch result.Verdict {
	case check.Illegal:
		return nil, illegal(opts.Model, result)
	case check.Unknown:
		return nil, sdk.FailCheck("the check could not tell whether the history, of %s, could have happened in some order: %s. Give time_limit more time, or give the operations a key, as the operations of each key are checked apart, with fewer that did not end among them", operations(result.Operations), result.Reason)
	}
	return map[string]any{
		"result":     result.Verdict,
		"operations": result.Operations,
		"keys":       result.Keys,
	}, nil
}

func parse(with map[string]any) (check.Options, []history.Entry, error) {
	opts := check.Options{TimeLimit: DefaultTimeLimit, Initial: with["initial"]}
	model, ok := with["model"].(string)
	if !ok || model == "" {
		return opts, nil, fmt.Errorf("model is required: one of %s", strings.Join(check.Models, ", "))
	}
	if check.ModelOps(model) == nil {
		return opts, nil, fmt.Errorf("model %q is not one of %s", model, strings.Join(check.Models, ", "))
	}
	opts.Model = model
	if v, ok := with["time_limit"]; ok && v != nil && v != "" {
		d, err := duration.Parse(v)
		if err != nil {
			return opts, nil, fmt.Errorf("time_limit: %w", err)
		}
		if d == 0 {
			return opts, nil, fmt.Errorf("time_limit must be above zero")
		}
		opts.TimeLimit = d
	}
	if _, ok := with["history"]; !ok {
		return opts, nil, fmt.Errorf(`history is required, as histories gives it, such as history: "{{ histories.settings }}"`)
	}
	entries, err := history.Parse(with["history"])
	if err != nil {
		return opts, nil, err
	}
	return opts, entries, nil
}

// illegal tells why a history could not have happened in any order.
func illegal(model string, r check.Result) error {
	c := r.Conflict
	var b strings.Builder
	b.WriteString("the operations of the history cannot be put in an order in which a single " + model + " gives every result seen")
	if c.Key != "" {
		b.WriteString(", for the key " + c.Key)
	}
	b.WriteString(":\n")
	if len(c.Placed) > 0 {
		b.WriteString("  the longest order found ends with\n")
		for _, e := range c.Placed {
			b.WriteString("    " + describe(e) + "\n")
		}
		b.WriteString("  and cannot go on with\n")
	} else {
		b.WriteString("  no order can begin with\n")
	}
	b.WriteString("    " + describe(c.Blocked) + "\n")
	b.WriteString("  nor with any operation that started after it ended")
	return sdk.FailCheck("%s", b.String())
}

// describe tells an operation: where it comes from, what it did, and when,
// in milliseconds since the run started.
func describe(e history.Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", e.Op, value(e.Value))
	fmt.Fprintf(&b, " (job %q, step %q", e.Job, e.Step)
	if e.Run > 0 {
		fmt.Fprintf(&b, ", run %d", e.Run)
	}
	fmt.Fprintf(&b, ", attempt %d) ", e.Attempt)
	if e.Ended {
		fmt.Fprintf(&b, "from %s to %s", ms(e.Start), ms(e.End))
	} else {
		fmt.Fprintf(&b, "from %s, which did not end", ms(e.Start))
	}
	return b.String()
}

// operations tells n operations.
func operations(n int) string {
	if n == 1 {
		return "1 operation"
	}
	return fmt.Sprintf("%d operations", n)
}

func value(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func ms(ns int64) string {
	return fmt.Sprintf("%.1fms", float64(ns)/float64(time.Millisecond))
}

func serve() {
	sdk.Serve(func(log hclog.Logger) sdk.Action {
		return &Action{log: log}
	})
}

// Spec declares the consistency action. It keeps to every kind of guard,
// as it only checks what it is given, and connects to nothing. It cannot
// run without model and history. A step of it needs no test: it fails when
// the history could not have happened, and says why.
func Spec() actionspec.Spec {
	return actionspec.Spec{
		Serve:      serve,
		Keeps:      []string{sdk.KindReadOnly, sdk.KindAllowHost},
		Params:     mapping.FieldTags(Req{}),
		ParamTypes: kind.Fields(Req{}),
		Contracts:  actionspec.NoContracts(),
		ReqFields:  []string{"model", "operations"},
		ResFields:  []string{"keys", "operations", "result"},
		ReqTypes:   map[string]string{"model": kind.String, "operations": kind.Number},
		ResTypes: map[string]string{
			"keys":       kind.Number,
			"operations": kind.Number,
			"result":     kind.String,
		},
		NeedsNoCheck: true,
		Required:     [][]string{{"model"}, {"history"}},
		Choices: map[string]actionspec.Choices{
			"model": {Values: slices.Clone(check.Models)},
		},
	}
}
