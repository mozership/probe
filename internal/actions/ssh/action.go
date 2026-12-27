package ssh

import (
	"errors"

	"github.com/hashicorp/go-hclog"
	"github.com/mozership/probe/internal/actionspec"
	"github.com/mozership/probe/internal/kind"
	"github.com/mozership/probe/internal/mapping"
	"github.com/mozership/probe/sdk"
)

type Action struct {
	log hclog.Logger
}

// Run runs the command in with over SSH. The password and key passphrase in
// with are hidden by the workflow runner, which learns them before the
// action starts and masks the records this action logs.
func (a *Action) Run(with map[string]any) (map[string]any, error) {
	ret, _, err := a.RunStep(sdk.Call{With: with})
	return ret, err
}

// RunStep runs the command as Run does, and asks the person running the
// workflow through call.Prompter what the server asks to log in that the
// parameters do not answer, such as a one-time code.
func (a *Action) RunStep(call sdk.Call) (map[string]any, map[string]any, error) {
	with := call.With
	// Validate that required parameters are provided
	if len(with) == 0 {
		return map[string]any{}, nil, errors.New("ssh action requires parameters in 'with' section. Please specify connection details like host, user, cmd")
	}

	sdk.LogParams(a.log, "received ssh request parameters", with)

	before := WithBefore(func(host string, port int, user string, cmd string) {
		a.log.Trace("ssh connection prepared", "host", host, "port", port, "user", user, "cmd", cmd)
	})
	// Only the name is logged: the value may be a secret.
	envRefused := WithEnvRefused(func(name string, err error) {
		a.log.Warn("ssh server refused an environment variable; the command runs without it (allow it with AcceptEnv in sshd_config)", "name", name, "error", err)
	})
	ret, err := Execute(with, before, envRefused, WithPrompter(call.Prompter))

	sdk.LogOutcome(a.log, "ssh command", ret, err)

	return ret, nil, err
}

func serve() {
	sdk.Serve(func(log hclog.Logger) sdk.Action {
		return &Action{log: log}
	})
}

// Spec declares the ssh action. It keeps to no guard, as it does not check
// what it is about to do against one, so that a guard refuses it unless it
// is allowed by name. It cannot run without host, user and cmd, and password
// or key_file, to log in with.
func Spec() actionspec.Spec {
	return actionspec.Spec{
		Serve:      serve,
		Keeps:      actionspec.KeepsNone(),
		Params:     mapping.FieldTags(Req{}),
		ParamTypes: kind.Fields(Req{}),
		Contracts:  actionspec.NoContracts(),
		ReqFields:  mapping.FieldTags(Req{}),
		ResFields:  mapping.FieldTags(Res{}),
		ReqTypes:   kind.Fields(Req{}),
		ResTypes:   kind.Fields(Res{}),
		Required:   [][]string{{"host"}, {"user"}, {"cmd"}, {"password", "key_file"}},
		Choices:    actionspec.NoChoices(),
	}
}
