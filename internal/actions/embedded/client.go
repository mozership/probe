package embedded

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/mozership/probe/internal/engine"
	"github.com/mozership/probe/internal/mapping"
	"github.com/mozership/probe/sdk"
)

type Req struct {
	Path string         `map:"path" validate:"required"`
	Vars map[string]any `map:"vars"`
	cb   *Callback
}

type Res struct {
	Code    int            `map:"code"`
	Outputs map[string]any `map:"outputs"`
	Report  string         `map:"report"`
	Error   string         `map:"error"`
	Dump    bool           `map:"dump"`
	// Credentials are what the job hid, which the job runs in a process of
	// its own to learn, for the run that embeds it to hide them too.
	Credentials []string `map:"credentials"`
}

type Result struct {
	Req    Req           `map:"req"`
	Res    Res           `map:"res"`
	RT     time.Duration `map:"rt"`
	Status int           `map:"status"`
}

type Option func(*Callback)

type Callback struct {
	before func(path string, vars map[string]any)
	after  func(result *Result)
	// runID is the run the job is part of, or empty for a run of its own.
	runID string
	// guard is the guard of the run the job is part of.
	guard sdk.Guard
	// actions are the names the workflow that embeds the job gives its
	// external actions.
	actions map[string]string
	// builtin are the names of the actions of Probe.
	builtin []string
	// needsNoCheck are the actions whose steps pass without a test.
	needsNoCheck []string
	// cleanups are those of the run the job is part of, or nil for a job
	// that cleans up after itself.
	cleanups *sdk.Cleanups
	// prompter is what the steps of the job ask the person running the run
	// with, or nil when no one is there to answer.
	prompter sdk.Prompter
}

func NewReq() *Req {
	return &Req{
		Vars: make(map[string]any),
	}
}

func (r *Req) Do() (*Result, error) {
	if r.Path == "" {
		return nil, fmt.Errorf("Req.Path is required")
	}

	result := &Result{Req: *r}

	// callback before
	if r.cb != nil && r.cb.before != nil {
		r.cb.before(r.Path, r.Vars)
	}

	start := time.Now()

	absPath, err := filepath.Abs(r.Path)
	if err != nil {
		return result, fmt.Errorf("failed to resolve path: %w", err)
	}
	var names map[string]string
	if r.cb != nil {
		names = r.cb.actions
	}
	job, err := engine.ReadJobFile(absPath, names)
	if err != nil {
		return result, err
	}

	// A local action in the job is found next to the job file, as one in a
	// workflow is found next to the workflow file.
	jobID := "embedded"
	printer := engine.NewPrinter(true)
	var opts []engine.StandaloneOption
	if r.cb != nil && r.cb.runID != "" {
		opts = append(opts, engine.WithRunID(r.cb.runID))
	}
	if r.cb != nil {
		opts = append(opts, engine.WithGuard(r.cb.guard), engine.WithActions(names), engine.WithBuiltinActions(r.cb.builtin), engine.WithNeedsNoCheck(r.cb.needsNoCheck), engine.WithCleanups(r.cb.cleanups), engine.WithPrompter(r.cb.prompter))
	}
	run := job.RunStandalone(r.Vars, printer, jobID, filepath.Dir(absPath), opts...)

	result.RT = time.Since(start)

	code := 0
	errorMsg := ""
	if !run.Success {
		code = 1
		// The message res.error has always carried for a failed step.
		errorMsg = "execution error in job_start: job execution failed"
	}
	if run.Err != nil {
		errorMsg = run.Err.Error()
	}
	// A step the guard refused refuses the step that embeds the job, so
	// that the run tells it as such, exits as it would, and does not retry.
	if run.Refused != nil {
		return result, run.Refused
	}

	result.Res = Res{
		Code:        code,
		Outputs:     run.Outputs,
		Report:      run.Report,
		Error:       errorMsg,
		Dump:        false, // Don't dump request/response for embedded jobs
		Credentials: printer.Masker().Learned(),
	}
	result.Status = code

	// callback after
	if r.cb != nil && r.cb.after != nil {
		r.cb.after(result)
	}

	// A step that fails is the embedded job's result, for the embedding step
	// to test. Only a job that could not run, such as one with an invalid
	// step, is an error.
	if run.Err != nil {
		detailedError := fmt.Sprintf("embedded job execution failed: %s", run.Err)
		if run.Report != "" {
			detailedError += "\nEmbedded job details:\n" + run.Report
		}
		return result, errors.New(detailedError)
	}

	return result, nil
}

func Execute(data map[string]any, opts ...Option) (map[string]any, error) {
	r := NewReq()

	cb := &Callback{}
	for _, opt := range opts {
		opt(cb)
	}
	r.cb = cb

	if err := mapping.MapToStructByTags(data, r); err != nil {
		return map[string]any{}, err
	}

	result, err := r.Do()
	if err != nil {
		// Even on error, try to return a structured result if we have one
		if result != nil {
			mapResult, mapErr := resultMap(result)
			if mapErr == nil {
				return mapResult, err
			}
		}
		return map[string]any{}, err
	}

	mapResult, err := resultMap(result)
	if err != nil {
		return map[string]any{}, err
	}

	return mapResult, nil
}

// resultMap is the result as the step gets it. A job that hid nothing has no
// credentials, which would show as hidden all the same.
func resultMap(result *Result) (map[string]any, error) {
	m, err := mapping.StructToMapByTags(result)
	if err != nil {
		return nil, err
	}
	if res, ok := m["res"].(map[string]any); ok && len(result.Res.Credentials) == 0 {
		delete(res, "credentials")
	}
	return m, nil
}

func WithBefore(f func(path string, vars map[string]any)) Option {
	return func(c *Callback) {
		c.before = f
	}
}

func WithAfter(f func(result *Result)) Option {
	return func(c *Callback) {
		c.after = f
	}
}

// WithGuard runs the job under the guard of the run of the step that
// embeds it.
func WithGuard(guard sdk.Guard) Option {
	return func(c *Callback) {
		c.guard = guard
	}
}

// WithActions reads the job by names, the names the workflow of the step
// that embeds it gives its external actions.
func WithActions(names map[string]string) Option {
	return func(c *Callback) {
		c.actions = names
	}
}

// WithBuiltinActions tells the job the names of the actions of Probe, so
// that a uses that names no action stops the job before any step runs.
func WithBuiltinActions(names []string) Option {
	return func(c *Callback) {
		c.builtin = names
	}
}

// WithNeedsNoCheck tells the job the names of the actions whose steps pass
// without a test, so that a step of one that has none is not counted as
// untested.
func WithNeedsNoCheck(names []string) Option {
	return func(c *Callback) {
		c.needsNoCheck = names
	}
}

// WithCleanups leaves what the steps of the job left behind for the rest of
// the run of the step that embeds it, which cleans up once it is over: the
// actions to call then are named in c.
func WithCleanups(c *sdk.Cleanups) Option {
	return func(cb *Callback) {
		cb.cleanups = c
	}
}

// WithPrompter has the steps of the job ask the person running the run with
// p, the Prompter of the step that embeds it.
func WithPrompter(p sdk.Prompter) Option {
	return func(c *Callback) {
		c.prompter = p
	}
}

// WithRunID runs the job as part of the run id names, the run of the step
// that embeds it, so that the actions of the job are told the same run.
func WithRunID(id string) Option {
	return func(c *Callback) {
		c.runID = id
	}
}
