package check

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/kind"
)

// The shapes of the names an expression of a step, or the skipif of a job,
// reads, from the fields of what it is evaluated against. What a step's
// action returns, under res and req, is added to them for the fields read
// once it has.
var stepShapes = withNoteShapes(contextShapes(reflect.TypeFor[engine.StepContext]()))

// withNoteShapes gives the entries of notes in shapes their fields: the
// context holds them as maps, for iteration and with to take as they are,
// so their fields are not those of a struct to read the shapes from. run
// is there only for a step of a repeated job.
func withNoteShapes(shapes map[string]expr.Shape) map[string]expr.Shape {
	str := expr.Shape{Kind: kind.String}
	number := expr.Shape{Kind: kind.Number}
	entry := expr.Shape{Kind: kind.Map, Fields: map[string]expr.Shape{
		"job":    str,
		"job_id": str,
		"step":   str,
		"index":  number,
		"status": str,
		"level":  str,
		"title":  str,
		"body":   str,
		"run":    number,
	}}
	shapes["notes"] = expr.Shape{Kind: kind.List, Elem: &entry}
	return shapes
}

// contextShapes returns the shapes of the names that a value of t, a struct
// an expression is evaluated against, gives by its fields' expr tags.
func contextShapes(t reflect.Type) map[string]expr.Shape {
	out := map[string]expr.Shape{}
	for f := range t.Fields() {
		if name := f.Tag.Get("expr"); name != "" {
			out[name] = typeShape(f.Type)
		}
	}
	return out
}

func typeShape(t reflect.Type) expr.Shape {
	if t.Kind() == reflect.Struct {
		return expr.Shape{Kind: kind.Map, Fields: contextShapes(t)}
	}
	k, _ := kind.OfType(t)
	return expr.Shape{Kind: k}
}

// checkTypes reports the expressions and templates that are sure to go
// wrong by the kinds of the values they read: an operator given values it
// does not take, as "id-" + 1 is, which fails, a comparison of values of
// kinds that are never equal, as res.code == "200 OK" is, which is never
// true, and a test or a skipif that does not come to true or false, which
// fails the step, or leaves it unskipped. The kinds known are those of
// what is written, such as 1 and "id-", of what the functions expressions
// have return, such as len(), of the fields of what a step is evaluated
// against, such as status, and of the fields an action declares of its res
// and req. Nothing else is known: vars and outputs are read as they are
// given, by --var too, and what is under a field, such as res.body, is
// data. A value whose kind is not known is taken to be of the kind that
// would be right.
func (c *checker) checkTypes() {
	forStrings("vars", c.wf.Vars, func(path, s string) {
		for _, input := range expr.TemplateExprs(s) {
			c.checkTypesOf(typesRead{path: path, field: path, input: input, template: true})
		}
	})
	c.eachExpr(func(e exprAt) {
		prefix := fmt.Sprintf("jobs[%d].", e.job)
		if e.step >= 0 {
			prefix = fmt.Sprintf("jobs[%d].steps[%d].", e.job, e.step)
		}
		r := typesRead{path: e.path, where: e.where, field: strings.TrimPrefix(e.path, prefix), input: e.input, outcome: notBoolOutcome(e)}
		r.template = e.field != "test" && e.field != "skipif" && e.field != "history.ok" && !strings.HasPrefix(e.field, "outputs.")
		// The name of a job is evaluated against the job, whose fields are
		// not those of a step, so only what it writes is known.
		if e.step >= 0 || e.field != "name" {
			r.names = stepShapes
		}
		if e.step >= 0 && e.result {
			r.names = c.resultShapes(c.wf.Jobs[e.job].Steps[e.step])
		}
		c.checkTypesOf(r)
	})
	for i, job := range c.wf.Jobs {
		if job.Repeat == nil {
			continue
		}
		names := repeatShapes(job)
		for _, t := range job.Repeat.Tests() {
			c.checkTypesOf(typesRead{
				path: fmt.Sprintf("jobs[%d].repeat.%s", i, t.Key), where: c.jobWhere(i), field: "repeat." + t.Key,
				input: t.Test, names: names, outcome: "so the job fails",
			})
		}
	}
}

// typesRead is an expression whose types checkTypes checks.
type typesRead struct {
	path, where, field, input string
	// template is whether input is written in a template, as {{input}}.
	template bool
	// names are the kinds of what it can read.
	names map[string]expr.Shape
	// outcome is what comes of input when it is not true or false; empty
	// when it does not have to be.
	outcome string
}

// notBoolOutcome returns what comes of e when it is not true or false, or
// "" when it does not have to be.
func notBoolOutcome(e exprAt) string {
	switch {
	case e.field == "test":
		return "so the step fails"
	case e.field == "history.ok":
		return "so the operation is recorded with an error, which the check refuses"
	case e.field == "skipif" && e.step >= 0:
		return "so the step is not skipped, whatever it comes to"
	case e.field == "skipif":
		return "so the job is not skipped, whatever it comes to"
	}
	return ""
}

// checkTypesOf reports r when it is sure to go wrong by the kinds of the
// values it reads.
func (c *checker) checkTypesOf(r typesRead) {
	if strings.TrimSpace(r.input) == "" {
		return
	}
	err := expr.CheckTypes(r.input, r.names, r.outcome != "")
	if err == nil {
		return
	}
	msg := engine.FirstLine(err.Error())
	var hints []string
	if h, ok := errors.AsType[*expr.HintError](err); ok {
		msg, hints = h.Err.Error(), h.Hints
	}
	if errors.Is(err, expr.ErrNotBool) {
		msg += ", " + r.outcome
	}
	if r.template {
		msg = fmt.Sprintf("template {{%s}}: %s", r.input, msg)
	}
	for _, h := range hints {
		msg += "; " + h
	}
	c.addOnce(SeverityError, r.path, r.where, "%s: %s", r.field, msg)
}

// resultShapes returns the shapes of the names an expression of st reads
// once its action has returned: those of stepShapes, with the fields of res
// and req whose kinds the action declares. A step of an external action
// reads its res and req as maps whose fields may hold anything.
func (c *checker) resultShapes(st *engine.Step) map[string]expr.Shape {
	out := maps.Clone(stepShapes)
	// What an external action returns is checked by no kind, whatever its
	// name: it may hold anything.
	if actionref.IsExternal(st.Uses) {
		return out
	}
	for name, types := range map[string]map[string]string{
		"req": c.opts.ReqTypes[st.Uses],
		"res": engine.ReadResTypes(c.opts.ResTypes[st.Uses]),
	} {
		fields := make(map[string]expr.Shape, len(types))
		for field, k := range types {
			fields[field] = expr.Shape{Kind: k}
		}
		out[name] = expr.Shape{Kind: kind.Map, Fields: fields}
	}
	return out
}

// repeatShapes returns the shapes of the names the tests of job, a repeated
// job, read: the fields of each of its steps, under steps and under
// baseline.steps, and vars, which may hold anything.
func repeatShapes(job engine.Job) map[string]expr.Shape {
	number := expr.Shape{Kind: kind.Number}
	rt := expr.Shape{Kind: kind.Map, Fields: map[string]expr.Shape{}}
	for _, f := range engine.RepeatRTFields {
		rt.Fields[f] = number
	}
	run := func(fields []string) expr.Shape {
		s := expr.Shape{Kind: kind.Map, Fields: map[string]expr.Shape{}}
		for _, f := range fields {
			s.Fields[f] = number
		}
		s.Fields[engine.RunFieldRT] = rt
		return s
	}
	steps := expr.Shape{Kind: kind.Map, Fields: map[string]expr.Shape{}}
	baseline := expr.Shape{Kind: kind.Map, Fields: map[string]expr.Shape{}}
	for j, st := range job.Steps {
		if st == nil {
			continue
		}
		id := st.IDAt(j)
		steps.Fields[id] = run(engine.RepeatRunFields)
		baseline.Fields[id] = run(engine.BaselineRunFields)
	}
	return map[string]expr.Shape{
		"vars":     {Kind: kind.Map},
		"steps":    steps,
		"baseline": {Kind: kind.Map, Fields: map[string]expr.Shape{"steps": baseline}},
	}
}
