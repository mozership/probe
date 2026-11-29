package main

import (
	"fmt"
	"os"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/actions"
	"github.com/mozership/probe/internal/envfile"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/varsfile"
	"github.com/mozership/probe/sdk"
)

func (c *Cmd) runProbe() int {
	p := c.newProbe(c.WorkflowPath)
	p.Config.Trace = c.Trace
	if c.Timing {
		p.Config.Timing = true
	}

	// The flag wins over PROBE_OUTPUT, which in turn wins over auto detection.
	outputMode := c.Output
	if outputMode == "" {
		outputMode = os.Getenv("PROBE_OUTPUT")
	}
	mode, err := probe.ParseOutputMode(outputMode)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Output = mode

	// Likewise the flag wins over PROBE_REPORT.
	spec := c.Report
	if spec == "" {
		spec = os.Getenv("PROBE_REPORT")
	}
	reports, err := report.ParseTargets(spec)
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Reports = reports

	// And over PROBE_BASELINE. The file is read before the run, so that a
	// run is not made for reports that cannot be compared.
	baseline := c.Baseline
	if baseline == "" {
		baseline = os.Getenv("PROBE_BASELINE")
	}
	if baseline != "" {
		r, err := report.ReadBaseline(baseline)
		if err != nil {
			c.errorf("--baseline: %v", err)
			return probe.ExitConfigError
		}
		p.Config.Baseline = r
	}

	guard, err := c.guard()
	if err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	p.Config.Guard = guard

	// The files give variables for the vars of the workflow to read, as
	// they read the environment.
	env, err := loadEnvFiles(c.EnvFiles)
	if err != nil {
		c.errorf("--env-file: %v", err)
		return probe.ExitConfigError
	}
	p.Config.Env = env
	vars, err := c.vars()
	if err != nil {
		c.errorf("--vars-file: %v", err)
		return probe.ExitConfigError
	}
	p.Config.Vars = vars

	if err := p.Do(); err != nil {
		c.errorf("%v", err)
		return probe.ExitConfigError
	}
	return p.ExitStatus()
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
