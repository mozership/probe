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

			if !c.isValidFlag(flagName) {
				return fmt.Errorf("unknown flag: %s", arg)
			}

			// A flag that takes a value has it after =, as --report=junit,
			// or as the next argument, as --report junit.
			if takesValue(flagName) && !hasValue {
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

// takesValue reports whether the flag of name takes a value.
func takesValue(name string) bool {
	switch name {
	case "output", "report", "baseline", "allow-host", "allow-action", "var", "vars-file", "env-file", "job":
		return true
	}
	return false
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

func (c *Cmd) isValidFlag(flagName string) bool {
	return slices.Contains(c.validFlags, flagName)
}

func (c *Cmd) isValid(flag string) bool {
	if idx := strings.Index(flag, "="); idx != -1 {
		flag = flag[:idx]
	}

	return slices.Contains(c.validFlags, strings.TrimLeft(flag, "-"))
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
