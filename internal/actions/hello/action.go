package hello

import (
	"maps"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/mozership/probe/internal/actionspec"
	"github.com/mozership/probe/internal/kind"
	"github.com/mozership/probe/sdk"
)

type Action struct {
	log hclog.Logger
}

func (a *Action) Run(with map[string]any) (map[string]any, error) {
	start := time.Now()
	a.log.Info("Hello!")

	// Create response data
	res := make(map[string]any)
	maps.Copy(res, with)
	res["status"] = 0   // Always success for hello action (ExitStatusSuccess)
	res["dump"] = false // Don't dump request/response for hello action

	// Return in expected structure
	result := map[string]any{
		"req":    with,
		"res":    res,
		"rt":     time.Since(start).String(),
		"status": 0,
	}

	return result, nil
}

func serve() {
	sdk.Serve(func(log hclog.Logger) sdk.Action {
		return &Action{log: log}
	})
}

// Spec declares the hello action. It keeps to every kind of guard, as it
// neither writes nor connects to anything, takes any key in with, and needs
// none. It returns the keys of with as its req, and in its res too, where it
// sets status and dump over the keys of the same names. Only those two are
// of a kind known, as the keys of with may hold anything. A step of it needs
// no test, as it does nothing that could fail.
func Spec() actionspec.Spec {
	return actionspec.Spec{
		Serve:        serve,
		Keeps:        []string{sdk.KindReadOnly, sdk.KindAllowHost},
		AnyParams:    true,
		ParamTypes:   actionspec.AnyParamTypes(),
		Contracts:    actionspec.NoContracts(),
		ReqFields:    []string{},
		ResFields:    []string{"dump", "status"},
		ReqTypes:     map[string]string{},
		ResTypes:     map[string]string{"dump": kind.Bool, "status": kind.Number},
		WithFields:   true,
		NeedsNoCheck: true,
		Required:     actionspec.NoneRequired(),
		Choices:      actionspec.NoChoices(),
	}
}
