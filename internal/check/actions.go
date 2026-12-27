package check

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mozership/probe/internal/actionref"
	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/expr"
	"github.com/mozership/probe/internal/kind"
	"github.com/mozership/probe/internal/suggest"
)

// defaultsPath returns the path of the defaults of action in the job at jp,
// or in the workflow when jp is empty, as the workflow writes them: by the
// action in full, or by a name its actions give it.
func (c *checker) defaultsPath(jp, action string) string {
	at := join(jp, "defaults") + "."
	path := at + action
	if _, ok := c.lines[path]; ok {
		return path
	}
	for _, name := range slices.Sorted(maps.Keys(c.wf.Actions)) {
		named := at + name
		if _, ok := c.lines[named]; ok && c.wf.Actions[name] == action {
			return named
		}
	}
	return path
}

func (c *checker) checkActions() {
	for i, job := range c.wf.Jobs {
		for j, st := range job.Steps {
			if st == nil {
				continue
			}
			path := fmt.Sprintf("jobs[%d].steps[%d].uses", i, j)
			if actionref.IsExternal(st.Uses) {
				if _, err := actionref.Parse(st.Uses); err != nil {
					c.add(SeverityError, c.line(path), c.stepWhere(i, j), "uses: %s", engine.FirstLine(err.Error()))
					continue
				}
				c.readParams(st.Uses, c.line(path), c.stepWhere(i, j))
				continue
			}
			if len(c.opts.Actions) == 0 || slices.Contains(c.opts.Actions, st.Uses) {
				continue
			}
			// A name still here is one that is wrong, which is told where
			// the workflow gives it.
			if _, named := c.wf.Actions[st.Uses]; named {
				continue
			}
			msg := fmt.Sprintf("unknown action %q", st.Uses)
			msg += suggest.Hint(st.Uses, c.opts.Actions)
			c.add(SeverityError, c.line(path), c.stepWhere(i, j), "%s", msg)
		}
	}
}

// checkEmbedded reads the job file of each step that embeds one, and those
// that job embeds in turn, and reports a uses in them that names no action:
// a job is read by the names of the workflow, so a name it uses must be one
// the workflow gives. A path that is a template is not known before the
// run, and a file that cannot be read is left to the run to report.
func (c *checker) checkEmbedded() {
	if len(c.opts.Actions) == 0 {
		return
	}
	for i, job := range c.wf.Jobs {
		for j, st := range job.Steps {
			if st == nil {
				continue
			}
			line := c.line(fmt.Sprintf("jobs[%d].steps[%d].with.path", i, j))
			engine.EachEmbeddedStep(st, map[string]bool{}, func(file string, k int, es *engine.Step) {
				uses := es.Uses
				// A name still here is one that is wrong, which is told
				// where the workflow gives it.
				if _, named := c.wf.Actions[uses]; named || slices.Contains(c.opts.Actions, uses) {
					return
				}
				if actionref.IsExternal(uses) {
					if _, err := actionref.Parse(uses); err != nil {
						c.add(SeverityError, line, c.stepWhere(i, j), "%s: step %d: uses: %s", file, k, engine.FirstLine(err.Error()))
					}
					return
				}
				msg := fmt.Sprintf("%s: step %d uses %q, which is not an action of Probe or a name under actions", file, k, uses)
				msg += suggest.Hint(uses, append(slices.Sorted(maps.Keys(c.wf.Actions)), c.opts.Actions...))
				c.add(SeverityError, line, c.stepWhere(i, j), "%s", msg)
			})
		}
	}
}

// readParams reads the params the external action uses declares in its
// action.yml, once for each action, for checkWith to check its with
// against, and the fields of res it declares, for checkResults. An action.yml that cannot be read leaves its with unchecked,
// with a warning, as the run reads it again and fails then if it still
// cannot.
func (c *checker) readParams(uses string, line int, where string) {
	if c.opts.Manifest == nil {
		return
	}
	if c.readManifests == nil {
		c.readManifests = map[string]bool{}
	}
	if c.readManifests[uses] {
		return
	}
	c.readManifests[uses] = true
	m, err := c.opts.Manifest(uses, c.wf.BaseDir())
	if err != nil {
		c.add(SeverityWarning, line, where, "uses: the keys of with are not checked, as action.yml could not be read: %s", engine.FirstLine(err.Error()))
		return
	}
	if m.Params != nil {
		c.params[uses] = m.Params
	}
	if m.Res != nil {
		c.resFields[uses] = m.Res
	}
	if len(m.Contracts) > 0 {
		c.contracts[uses] = m.Contracts
	}
	if len(m.Choices) > 0 {
		choices := make(map[string]Choices, len(m.Choices))
		for key, choice := range m.Choices {
			choices[key] = Choices{Values: choice.Values, IgnoreCase: choice.IgnoreCase}
		}
		c.choices[uses] = choices
	}
}

// checkWith checks the keys of each step's with, and of the defaults of
// each job and of the workflow, against those the action takes. A key of a
// step's with that came from defaults is checked there, on the line it is
// written on, and a key that holds a template, which names a key only when
// it runs, is not checked.
func (c *checker) checkWith() {
	c.checkDefaults(c.wf.Defaults, "", "")
	shared, _ := c.wf.Defaults.(map[string]any)
	for i, job := range c.wf.Jobs {
		jp := fmt.Sprintf("jobs[%d]", i)
		c.checkDefaults(job.Defaults, jp, c.jobWhere(i))
		defaults, _ := job.Defaults.(map[string]any)
		for j, st := range job.Steps {
			if st == nil {
				continue
			}
			sp := fmt.Sprintf("%s.steps[%d].with", jp, j)
			// A key the step's with lacks comes from the defaults of its
			// job or of the workflow, where it is checked. A key the step
			// writes, by itself or by a YAML alias or merge key, is checked
			// here.
			inherited, _ := defaults[st.Uses].(map[string]any)
			fromWorkflow, _ := shared[st.Uses].(map[string]any)
			own := func(key string) bool {
				if _, written := c.lines[sp+"."+key]; written {
					return true
				}
				_, fromJob := inherited[key]
				_, fromShared := fromWorkflow[key]
				return !fromJob && !fromShared
			}
			c.withKeys(st.Uses, st.With, sp, c.stepWhere(i, j), "with", own)
		}
	}
}

// checkDefaults checks v, the defaults of the job at jp, or of the workflow
// when jp is empty: that each names an action, and that its keys are ones
// the action takes.
func (c *checker) checkDefaults(v any, jp, where string) {
	defaults, ok := v.(map[string]any)
	if !ok {
		return
	}
	for _, action := range slices.Sorted(maps.Keys(defaults)) {
		path := c.defaultsPath(jp, action)
		if _, named := c.wf.Actions[action]; named && !slices.Contains(c.opts.Actions, action) {
			continue
		}
		if len(c.opts.Actions) > 0 && !slices.Contains(c.opts.Actions, action) && !actionref.IsExternal(action) {
			msg := fmt.Sprintf("defaults: no action is named %q, so its defaults apply to no step", action)
			msg += suggest.Hint(action, c.opts.Actions)
			c.add(SeverityError, c.line(path), where, "%s", msg)
			continue
		}
		if actionref.IsExternal(action) {
			if _, err := actionref.Parse(action); err == nil {
				c.readParams(action, c.line(path), where)
			}
		}
		with, _ := defaults[action].(map[string]any)
		field := path
		if jp != "" {
			field = strings.TrimPrefix(path, jp+".")
		}
		c.withKeys(action, with, path, where, field, func(string) bool { return true })
	}
}

// withKeys checks the keys of with, at path, against those action takes,
// for each key own says belongs there.
func (c *checker) withKeys(action string, with map[string]any, path, where, field string, own func(string) bool) {
	// An action whose keys are not known, as an external one whose
	// action.yml lists no params, may still declare the values of some.
	params, known := c.params[action]
	for _, key := range slices.Sorted(maps.Keys(with)) {
		// A key that holds a template names its key only when it runs. One
		// that holds an opener left unclosed is text, which is sent as it is.
		if expr.HasTemplate(key) || !own(key) {
			continue
		}
		if !known || slices.Contains(params, key) {
			c.withKind(action, key, with[key], path, where, field)
			c.withValue(action, key, with[key], path, where, field)
			continue
		}
		msg := fmt.Sprintf("%s: unknown key %q for the %s action", field, key, action)
		msg += suggest.Hint(key, params)
		c.add(SeverityError, c.line(path+"."+key), where, "%s", msg)
	}
}

// withKind reports v, the value of key in with at path, when the key takes a
// map or a list and v is of another kind, which the action refuses. A value
// that is a template is known only when it runs, unless it has text around
// it, which makes it a string; and one with nothing in it leaves the key to
// its default. Neither is reported. The finding does not show v, which may
// be a secret, as in env: "TOKEN=...".
func (c *checker) withKind(action, key string, v any, path, where, field string) {
	want := c.opts.ParamTypes[action][key]
	takes := map[string]string{kind.Map: "a map of names to values", kind.List: "a list"}[want]
	got, known := kind.Of(v)
	if takes == "" || !known || got == want || kind.Empty(v) {
		return
	}
	if s, ok := v.(string); ok && strings.TrimSpace(expr.ReplaceTemplates(s, "")) == "" {
		return
	}
	c.add(SeverityError, c.line(path+"."+key), where, "%s: %s is a %s, which the %s action does not take; it takes %s", field, key, got, action, takes)
}

// withValue reports v, the value of key in with at path, when the key takes
// only some values and v is not one of them. A value that holds a template
// is known only when it runs, and an empty one leaves the key to its
// default, so neither is checked. A number or a boolean is compared as the
// text an action is given for it, as 1 for "1", and the spaces around a
// value are left out, as some actions leave them out, so that only a value
// no action could take is reported.
func (c *checker) withValue(action, key string, v any, path, where, field string) {
	choices, ok := c.choices[action][key]
	if !ok || v == nil {
		return
	}
	s, isString := v.(string)
	switch v.(type) {
	case string:
	case map[string]any, []any:
	default:
		s = fmt.Sprintf("%v", v)
	}
	text := strings.TrimSpace(s)
	if isString && (text == "" || expr.HasTemplate(s)) {
		return
	}
	if slices.ContainsFunc(choices.Values, func(want string) bool {
		return text == want || choices.IgnoreCase && strings.EqualFold(text, want)
	}) {
		return
	}
	shown := fmt.Sprintf("%v", v)
	if isString {
		shown = strconv.Quote(s)
	}
	msg := fmt.Sprintf("%s: %s %s is not a value the %s action takes; it takes %s", field, key, shown, action, orList(choices.Values))
	if s != "" {
		msg += suggest.Hint(text, choices.Values)
	}
	c.add(SeverityError, c.line(path+"."+key), where, "%s", msg)
}

// orList joins values as a list of which one is meant: a, b or c.
func orList(values []string) string {
	if len(values) <= 1 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

// checkRequired reports a step whose with, the defaults merged into it,
// lacks a key its action cannot run without, as the action refuses to run
// it. A with with a key that holds a template, which names its key only
// when it runs, is not checked.
func (c *checker) checkRequired() {
	for i, job := range c.wf.Jobs {
		for j, st := range job.Steps {
			if st == nil {
				continue
			}
			groups := c.opts.Required[st.Uses]
			if len(groups) == 0 || slices.ContainsFunc(slices.Collect(maps.Keys(st.With)), expr.HasTemplate) {
				continue
			}
			var missing [][]string
			for _, group := range groups {
				if !slices.ContainsFunc(group, func(key string) bool { _, ok := st.With[key]; return ok }) {
					missing = append(missing, group)
				}
			}
			if len(missing) > 0 {
				path := fmt.Sprintf("jobs[%d].steps[%d].with", i, j)
				c.add(SeverityError, c.line(path), c.stepWhere(i, j), "with: the %s action cannot run without %s, which neither the step nor its defaults give", st.Uses, requiredNames(missing))
			}
		}
	}
}

// requiredNames tells the keys of groups, each of which a step lacks, as the
// first key of each and the keys that stand for them: a group of two as url
// or get, and one of more as method, or a key that stands for it, such as
// get.
func requiredNames(groups [][]string) string {
	var names, others []string
	for _, group := range groups {
		switch len(group) {
		case 1:
			names = append(names, group[0])
		case 2:
			names = append(names, group[0]+" or "+group[1])
		default:
			names = append(names, group[0])
			for _, k := range group[1:] {
				if !slices.Contains(others, k) {
					others = append(others, k)
				}
			}
		}
	}
	out := engine.ListNames(names)
	switch {
	case len(others) == 0:
	case len(names) == 1:
		out += fmt.Sprintf(", or a key that stands for it, such as %s", others[0])
	default:
		out += fmt.Sprintf(", or a key that stands for them, such as %s", others[0])
	}
	return out
}
