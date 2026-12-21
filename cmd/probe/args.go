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
	skipNext := false

	for i := range args {
		if skipNext {
			skipNext = false
			continue
		}

		arg := args[i]

		if arg == "--" {
			operands = len(nonFlagArgs)
			nonFlagArgs = append(nonFlagArgs, args[i+1:]...)
			break
		}

		// A - alone is the standard input, for fmt.
		if strings.HasPrefix(arg, "-") && arg != "-" {
			// Handle flags
			flagName := strings.TrimLeft(arg, "-")

			// Handle flags with "=" (e.g., --flag=value)
			flagValue := ""
			hasValue := false
			if idx := strings.Index(flagName, "="); idx != -1 {
				flagValue = flagName[idx+1:]
				hasValue = true
				flagName = flagName[:idx]
			}

			spec, ok := lookupFlag(flagName)
			if !ok {
				return fmt.Errorf("unknown flag: %s", arg)
			}

			// A flag that takes a value has it after =, as --report=junit,
			// or as the next argument, as --report junit.
			if spec.takesValue && !hasValue {
				// - alone is the standard input, which only --vars-file reads.
				next := ""
				if i+1 < len(args) {
					next = args[i+1]
				}
				if i+1 >= len(args) || strings.HasPrefix(next, "-") && (next != "-" || flagName != "vars-file") {
					return fmt.Errorf("flag needs an argument: %s", arg)
				}
				flagValue = args[i+1]
				skipNext = true
			}

			// Set the appropriate flag
			switch flagName {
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
				if arg != "-vv" {
					return fmt.Errorf("unknown flag: %s", arg)
				}
				c.Verbose = true
				c.Trace = true
			case "mermaid":
				c.DagMermaid = true
			case "check":
				c.FmtCheck = true
			case "base":
				if strings.TrimSpace(flagValue) == "" {
					return fmt.Errorf("flag needs an argument: %s", arg)
				}
				c.Base = flagValue
			case "output":
				if _, err := probe.ParseOutputMode(flagValue); err != nil {
					return err
				}
				c.Output = flagValue
			case "read-only":
				// --read-only alone turns it on; --read-only=false turns it
				// off over PROBE_READ_ONLY.
				c.ReadOnly = true
				if hasValue {
					v, err := parseBool(flagValue)
					if err != nil {
						return fmt.Errorf("%s: %w", arg, err)
					}
					c.ReadOnly = v
				}
				c.markGuardFlag(flagName)
			case "allow-host", "allow-action":
				if flagName == "allow-host" {
					c.AllowHosts = flagValue
				} else {
					c.AllowActions = flagValue
				}
				c.markGuardFlag(flagName)
			case "var", "env-file", "job":
				// Each can be given more than once.
				if flagName == "env-file" || flagName == "job" {
					items := splitList(flagValue)
					if len(items) == 0 {
						return fmt.Errorf("flag needs an argument: %s", arg)
					}
					if flagName == "job" {
						c.Jobs = append(c.Jobs, items...)
					} else {
						c.EnvFiles = append(c.EnvFiles, items...)
					}
					break
				}
				if _, _, err := parseVar(flagValue); err != nil {
					return err
				}
				c.Vars = append(c.Vars, flagValue)
			case "vars-file":
				if strings.TrimSpace(flagValue) == "" {
					return fmt.Errorf("flag needs an argument: %s", arg)
				}
				if c.VarsFile != "" {
					return fmt.Errorf("--vars-file can be given once")
				}
				c.VarsFile = flagValue
			case "report":
				if _, err := report.ParseTargets(flagValue); err != nil {
					return err
				}
				c.Report = flagValue
			case "baseline":
				c.Baseline = flagValue
			default:
				// A flag of flagSpecs that this switch does not set.
				return fmt.Errorf("unknown flag: %s", arg)
			}
		} else {
			// Non-flag arguments
			nonFlagArgs = append(nonFlagArgs, arg)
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
