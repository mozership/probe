package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/mozership/probe"
	"github.com/mozership/probe/internal/report"
	"github.com/mozership/probe/internal/suggest"
)

// parseArgs parses command line arguments manually to allow options after arguments
func (c *Cmd) parseArgs(args []string) error {
	var nonFlagArgs []string
	// operands are how many of nonFlagArgs came before a --, after which
	// every argument is a file, a subcommand's name included.
	operands := -1

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			operands = len(nonFlagArgs)
			nonFlagArgs = append(nonFlagArgs, args[i+1:]...)
			break
		}

		// A - alone is the standard input, for fmt.
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			nonFlagArgs = append(nonFlagArgs, arg)
			continue
		}

		f, tookNext, err := readFlag(arg, args[i+1:])
		if err != nil {
			return err
		}
		if tookNext {
			i++
		}
		if err := c.setFlag(f); err != nil {
			return err
		}
	}

	// Check if first non-flag argument is a subcommand
	if len(nonFlagArgs) > 0 && operands != 0 && isSubCommand(nonFlagArgs[0]) {
		c.SubCommand = nonFlagArgs[0]
		c.SubCommandArgs = nonFlagArgs[1:]
	} else if len(nonFlagArgs) > 0 {
		// Files given apart are merged as those given with commas are.
		c.WorkflowPath = strings.Join(nonFlagArgs, ",")
		if operands != 0 {
			c.firstFile = nonFlagArgs[0]
		}
	}

	return nil
}

// givenFlag is a flag as it was given on the command line.
type givenFlag struct {
	flagSpec
	// arg is the argument as it was written, and name the flag's name in
	// it, long or short.
	arg, name string
	// value is the flag's value, and hasValue tells whether it came after
	// a =.
	value    string
	hasValue bool
}

func (f givenFlag) errUnknown() error {
	return fmt.Errorf("unknown flag: %s", f.arg)
}

func (f givenFlag) errNoValue() error {
	return fmt.Errorf("flag needs an argument: %s", f.arg)
}

// readFlag reads the flag that arg gives. rest are the arguments after it,
// and tookNext tells whether the first of them is the flag's value.
func readFlag(arg string, rest []string) (f givenFlag, tookNext bool, err error) {
	f.arg = arg
	// Handle flags with "=" (e.g., --flag=value)
	f.name, f.value, f.hasValue = strings.Cut(strings.TrimLeft(arg, "-"), "=")

	spec, ok := lookupFlag(f.name)
	if !ok {
		return f, false, f.errUnknown()
	}
	f.flagSpec = spec

	// A flag that takes a value has it after =, as --report=junit,
	// or as the next argument, as --report junit.
	if !f.takesValue || f.hasValue {
		return f, false, nil
	}
	if len(rest) == 0 {
		return f, false, f.errNoValue()
	}
	// - alone is the standard input, which only --vars-file reads.
	next := rest[0]
	if strings.HasPrefix(next, "-") && (next != "-" || f.name != "vars-file") {
		return f, false, f.errNoValue()
	}
	f.value = next
	return f, true, nil
}

// setFlag sets what the flag f is for.
func (c *Cmd) setFlag(f givenFlag) error {
	if f.takesValue {
		return c.setValueFlag(f)
	}
	return c.setSwitchFlag(f)
}

// setSwitchFlag sets a flag that takes no value.
func (c *Cmd) setSwitchFlag(f givenFlag) error {
	switch f.name {
	case "help", "h":
		c.Help = true
	case "version":
		c.Version = true
	case "timing":
		c.Timing = true
	case "mutate":
		c.Mutate = true
	case "record":
		c.Record = true
	case "baseline-strict":
		c.BaselineStrict = true
	case "verbose", "v":
		// A second one, as -v -v, is -vv.
		c.Trace = c.Verbose
		c.Verbose = true
	case "vv":
		// Only as -vv, without a value: it is -v given twice.
		if f.arg != "-vv" {
			return f.errUnknown()
		}
		c.Verbose = true
		c.Trace = true
	case "mermaid":
		c.DagMermaid = true
	case "check":
		c.FmtCheck = true
	case "read-only":
		return c.setReadOnly(f)
	default:
		// A flag of flagSpecs that this switch does not set.
		return f.errUnknown()
	}
	return nil
}

// setValueFlag sets a flag that takes a value.
func (c *Cmd) setValueFlag(f givenFlag) error {
	switch f.name {
	case "base":
		if strings.TrimSpace(f.value) == "" {
			return f.errNoValue()
		}
		c.Base = f.value
	case "output":
		if _, err := probe.ParseOutputMode(f.value); err != nil {
			return err
		}
		c.Output = f.value
	case "allow-host":
		c.AllowHosts = f.value
		c.markGuardFlag(f.name)
	case "allow-action":
		c.AllowActions = f.value
		c.markGuardFlag(f.name)
	case "var":
		if _, _, err := parseVar(f.value); err != nil {
			return err
		}
		c.Vars = append(c.Vars, f.value)
	case "env-file":
		return appendList(&c.EnvFiles, f)
	case "job":
		return appendList(&c.Jobs, f)
	case "vars-file":
		return c.setVarsFile(f)
	case "report":
		if _, err := report.ParseTargets(f.value); err != nil {
			return err
		}
		c.Report = f.value
	case "baseline":
		c.Baseline = f.value
	default:
		// A flag of flagSpecs that this switch does not set.
		return f.errUnknown()
	}
	return nil
}

// setReadOnly sets --read-only, which alone turns it on; --read-only=false
// turns it off over PROBE_READ_ONLY.
func (c *Cmd) setReadOnly(f givenFlag) error {
	c.ReadOnly = true
	if f.hasValue {
		v, err := parseBool(f.value)
		if err != nil {
			return fmt.Errorf("%s: %w", f.arg, err)
		}
		c.ReadOnly = v
	}
	c.markGuardFlag(f.name)
	return nil
}

func (c *Cmd) setVarsFile(f givenFlag) error {
	if strings.TrimSpace(f.value) == "" {
		return f.errNoValue()
	}
	if c.VarsFile != "" {
		return fmt.Errorf("--vars-file can be given once")
	}
	c.VarsFile = f.value
	return nil
}

// appendList adds the items of a flag that takes a comma-separated list,
// and can be given more than once, to list.
func appendList(list *[]string, f givenFlag) error {
	items := splitList(f.value)
	if len(items) == 0 {
		return f.errNoValue()
	}
	*list = append(*list, items...)
	return nil
}

// flagSpec is a flag of probe. One without a description is not listed
// under Options: -vv is told of with -v, and --mermaid, --check and --base
// with their subcommands.
type flagSpec struct {
	long, short string
	takesValue  bool
	description string
}

var flagSpecs = []flagSpec{
	{"help", "h", false, "Show command usage"},
	{"version", "", false, "Show version information"},
	{"timing", "", false, "Show timing (start time, response time)"},
	{"mutate", "", false, "Change each response a test held for, and show what changes it lets through"},
	{"verbose", "v", false, "Show each step's request, response and test; -vv also how actions are run"},
	{"vv", "", false, ""},
	{"mermaid", "", false, ""},
	{"check", "", false, ""},
	{"base", "", true, ""},
	{"output", "", true, "Report output: auto, spinner or stream (env: PROBE_OUTPUT)"},
	{"report", "", true, "Write reports: json, junit, markdown, github-summary as format[=path],... (env: PROBE_REPORT)"},
	{"baseline", "", true, "Compare the response times, and the responses recorded, to those of a --report json file (env: PROBE_BASELINE)"},
	{"baseline-strict", "", false, "Fail a run whose responses differ from those the --baseline recorded"},
	{"record", "", false, "Record each step's response in the --report json file, for a later run to compare with"},
	{"read-only", "", false, "Refuse what writes, such as an HTTP POST or an UPDATE (env: PROBE_READ_ONLY)"},
	{"allow-host", "", true, "Refuse connecting to hosts but these, as host[:port] or *.domain,... (env: PROBE_ALLOW_HOSTS)"},
	{"allow-action", "", true, "Run these actions under --read-only or --allow-host although they do not keep to them (env: PROBE_ALLOW_ACTIONS)"},
	{"var", "", true, "Give a var of the workflow as name=value, in place of what it writes; can be repeated"},
	{"vars-file", "", true, "Give vars of the workflow as a JSON object read from a file, or from the standard input as -"},
	{"env-file", "", true, "Read variables for the vars from files of NAME=value lines, as file,...; can be repeated"},
	{"job", "", true, "Run only these jobs, by id or name, as job,..., with the jobs they need and the always jobs after them; can be repeated"},
}

// lookupFlag returns the flag whose long or short name is name, given
// without its dashes.
func lookupFlag(name string) (flagSpec, bool) {
	for _, f := range flagSpecs {
		if f.long == name || f.short != "" && f.short == name {
			return f, true
		}
	}
	return flagSpec{}, false
}

var subCommands = []string{"gen", "dag", "check", "fmt", "coverage", "guide", "skill", "manifest", "licenses", "serve"}

func isSubCommand(name string) bool {
	return slices.Contains(subCommands, name)
}

// mistypedSubCommand returns the subcommand that name, given as a workflow
// file, likely meant, when it looks like neither a path nor a YAML file,
// is close to a subcommand's name, and no file has it.
func mistypedSubCommand(name string) string {
	if name == "" || strings.ContainsAny(name, `./\*?[`) {
		return ""
	}
	s := suggest.Closest(name, subCommands)
	if s == "" {
		return ""
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		return ""
	}
	return s
}

func (c *Cmd) markGuardFlag(name string) {
	if c.guardFlags == nil {
		c.guardFlags = map[string]bool{}
	}
	c.guardFlags[name] = true
}

// parseVar reads a --var, name=value. The value is all that comes after the
// first =, and may be empty.
func parseVar(s string) (name, value string, err error) {
	name, value, ok := strings.Cut(s, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return "", "", fmt.Errorf("--var must be name=value, not %q", s)
	}
	return name, value, nil
}

// parseBool reads the value of a boolean flag or environment variable:
// true or 1, and false, 0 or empty.
func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "0", "false":
		return false, nil
	case "1", "true":
		return true, nil
	default:
		return false, fmt.Errorf("must be true or false, not %q", s)
	}
}

// splitList splits a comma-separated list, leaving out empty entries.
func splitList(s string) []string {
	var out []string
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
