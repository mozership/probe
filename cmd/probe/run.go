package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/mattn/go-isatty"
	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/display"
	"github.com/mozership/probe/internal/envfile"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/varsfile"
	"github.com/mozership/probe/sdk"
)

func (c *Cmd) runProbe() int {
	p := c.newProbe(c.WorkflowPath)
	if err := c.configure(&p.Config); err != nil {
		return c.fail(err)
	}
	exportBackground(os.Stdout, display.LightTerminal)
	if err := p.Do(); err != nil {
		return c.fail(err)
	}
	return p.ExitStatus()
}

// configure sets what the flags, and the environment variables of those not
// given, tell of the run of a workflow.
func (c *Cmd) configure(cfg *probe.Config) error {
	cfg.Trace = c.Trace
	if c.Timing {
		cfg.Timing = true
	}
	cfg.Mutate = c.Mutate
	cfg.Record = c.Record
	cfg.StrictBaseline = c.BaselineStrict

	// A flag wins over PROBE_OUTPUT, which in turn wins over auto detection.
	mode, err := probe.ParseOutputMode(flagOrEnv(c.Output, "PROBE_OUTPUT"))
	if err != nil {
		return err
	}
	cfg.Output = mode

	reports, err := report.ParseTargets(flagOrEnv(c.Report, "PROBE_REPORT"))
	if err != nil {
		return err
	}
	cfg.Reports = reports
	if c.Record && !writesJSON(reports) {
		return errors.New("--record writes the responses in the JSON report: give --report json too")
	}

	// The file is read before the run, so that a run is not made for
	// reports that cannot be compared.
	if baseline := flagOrEnv(c.Baseline, "PROBE_BASELINE"); baseline != "" {
		r, err := report.ReadBaseline(baseline)
		if err != nil {
			return fmt.Errorf("--baseline: %w", err)
		}
		cfg.Baseline = r
	}
	if c.BaselineStrict {
		switch {
		case cfg.Baseline == nil:
			return errors.New("--baseline-strict compares the responses with those of --baseline: give --baseline too")
		case !cfg.Baseline.HasResponses():
			return errors.New("--baseline-strict: the baseline records no response; write it with --record")
		}
	}

	guard, err := c.guard()
	if err != nil {
		return err
	}
	cfg.Guard = guard

	// The files give variables for the vars of the workflow to read, as
	// they read the environment.
	env, err := loadEnvFiles(c.EnvFiles)
	if err != nil {
		return fmt.Errorf("--env-file: %w", err)
	}
	cfg.Env = env
	vars, err := c.vars()
	if err != nil {
		return fmt.Errorf("--vars-file: %w", err)
	}
	cfg.Vars = vars
	cfg.Terminal = c.terminal()
	return nil
}

// terminal returns the terminal the standard input is, for the actions of
// the run to ask the person running it, or nil when it is not one, as in CI
// and under probe serve.
func (c *Cmd) terminal() probe.Terminal {
	f, ok := c.inReader.(*os.File)
	if !ok || !isatty.IsTerminal(f.Fd()) {
		return nil
	}
	return probe.NewTerminal(f)
}

// flagOrEnv returns the value of a flag, or the environment variable env
// when the flag is empty, given so or not.
func flagOrEnv(flag, env string) string {
	if flag != "" {
		return flag
	}
	return os.Getenv(env)
}

// newProbe returns the Probe of the workflow at path, with the built-in
// actions, and the jobs the --job flags select, which writes its warnings to
// the error writer.
func (c *Cmd) newProbe(path string) *probe.Probe {
	p := probe.New(path, c.Verbose)
	actions.Configure(&p.Config)
	p.Config.Warn = c.errWriter
	p.Config.Jobs = c.Jobs
	return p
}

// vars returns the vars the run is given, by name: those of --vars-file,
// and over them those of the --var flags, the one given last of a name.
func (c *Cmd) vars() (map[string]string, error) {
	var vars map[string]string
	if c.VarsFile != "" {
		var err error
		if vars, err = varsfile.Read(c.VarsFile, c.inReader); err != nil {
			return nil, err
		}
	}
	if len(c.Vars) == 0 {
		return vars, nil
	}
	if vars == nil {
		vars = make(map[string]string, len(c.Vars))
	}
	for _, v := range c.Vars {
		// Each was checked as it was parsed.
		name, value, _ := parseVar(v)
		vars[name] = value
	}
	return vars, nil
}

// loadEnvFiles reads the variables the files at paths give, by name, for
// the vars of the workflow to read as they read the environment. Among the
// files, the last to give a variable wins.
//
// They are not set in the environment of this process: Probe's own
// settings, such as the guard of the run, and the environment of the
// actions it runs stay what the person running it set, whatever a file
// says.
func loadEnvFiles(paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	env := map[string]string{}
	for _, path := range paths {
		vars, err := envfile.Read(path)
		if err != nil {
			return nil, err
		}
		for _, v := range vars {
			env[v.Name] = v.Value
		}
	}
	return env, nil
}

// guard returns the guard of the run from the flags, each of which wins over
// its environment variable when it is given, even empty or false:
// PROBE_READ_ONLY, PROBE_ALLOW_HOSTS and PROBE_ALLOW_ACTIONS.
func (c *Cmd) guard() (sdk.Guard, error) {
	readOnly := c.ReadOnly
	if !c.guardFlags["read-only"] {
		v, err := parseBool(os.Getenv("PROBE_READ_ONLY"))
		if err != nil {
			return sdk.Guard{}, fmt.Errorf("PROBE_READ_ONLY %w", err)
		}
		readOnly = v
	}
	hosts := c.AllowHosts
	if !c.guardFlags["allow-host"] {
		hosts = os.Getenv("PROBE_ALLOW_HOSTS")
	}
	allowed := c.AllowActions
	if !c.guardFlags["allow-action"] {
		allowed = os.Getenv("PROBE_ALLOW_ACTIONS")
	}
	return sdk.Guard{
		ReadOnly:     readOnly,
		AllowHosts:   splitList(hosts),
		AllowActions: splitList(allowed),
		Keeps:        actions.Keeps(),
	}, nil
}

// writesJSON reports whether targets has a JSON report, which --record
// writes the responses in.
func writesJSON(targets []report.Target) bool {
	for _, t := range targets {
		if t.Format == report.JSON {
			return true
		}
	}
	return false
}
