package app

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/presets/standard"
)

// HostProfile configures an application-specific startup host. Bootstrap must
// contain a Launcher at "bootstrap" and Finish must be non-nil. False policy
// flags leave argument parsing and signal handling to application startup plugins.
// On normal return (including errors), Finish runs once after bootstrap cleanup
// and reports the final diagnostic
// to stderr, and returns the process exit code. It must not hold business resources.
// Finish is not called on panic; panic cleanup follows WithRoot's contract.
// Callers must not mutate Bootstrap while the host is using it.
type HostProfile struct {
	Bootstrap        map[string]any
	FrameworkPrefix  bool
	FrameworkSignals bool
	Finish           func(err error, stderr io.Writer) int
}

func runHost(call launch.Invocation, profiles ...HostProfile) int {
	if len(profiles) == 0 {
		return runDefaultHost(call)
	}
	if call.Out == nil {
		call.Out = io.Discard
	}
	if call.Err == nil {
		call.Err = io.Discard
	}
	if len(profiles) != 1 || profiles[0].Bootstrap == nil || profiles[0].Finish == nil {
		fmt.Fprintln(call.Err, "pluginkit app: exactly one valid host profile is required")
		return 2
	}
	profile := profiles[0]
	var path string
	if profile.FrameworkPrefix {
		var rest []string
		var help bool
		var err error
		path, rest, help, err = parseBootstrapPrefix(call.Args)
		if err != nil {
			return profile.Finish(err, call.Err)
		}
		if help {
			_, err = fmt.Fprintln(call.Out, "usage: app [--bootstrap path] [application arguments]\n       app --help")
			return profile.Finish(err, call.Err)
		}
		call.Args = rest
	}
	standard.Register()
	ctx := context.Background()
	if profile.FrameworkSignals {
		signalCtx, stop, _ := notifyTermination(ctx)
		defer stop()
		ctx = signalCtx
	}
	return profile.Finish(executeProfile(ctx, path, profile.Bootstrap, call), call.Err)
}

func executeProfile(ctx context.Context, path string, graph map[string]any, call launch.Invocation) error {
	if err := ctx.Err(); err != nil {
		return launch.Execute(ctx, nil, call)
	}
	if path != "" {
		doc, err := configio.ReadFile(path)
		if err != nil {
			return err
		}
		graph, err = configio.Decode(doc)
		if err != nil {
			return err
		}
	}
	if graph == nil {
		return errors.New("pluginkit app: missing bootstrap graph")
	}
	return launch.Execute(ctx, graph, call)
}
