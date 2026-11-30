package app

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/presets/standard"
	"github.com/lengzhao/pluginkit/build"
	"strings"
)

const basicUsage = "usage: app [--bootstrap path] [command] [options]\n       app [--config path] [--root id]\n       app --help\n       app [--bootstrap path] help [command]"

func parseBootstrapPrefix(args []string) (path string, rest []string, help bool, err error) {
	seen := false
	for len(args) > 0 {
		token := args[0]
		if token == "--help" || token == "-h" {
			return path, nil, true, nil
		}
		if token != "--bootstrap" && !strings.HasPrefix(token, "--bootstrap=") {
			return path, args, false, nil
		}
		if seen {
			return "", nil, false, &launch.UsageError{Flag: "bootstrap", Reason: "must be specified once"}
		}
		seen = true
		if token == "--bootstrap" {
			if len(args) < 2 {
				return "", nil, false, &launch.UsageError{Flag: "bootstrap", Reason: "requires a value"}
			}
			path = args[1]
			args = args[2:]
		} else {
			path = strings.TrimPrefix(token, "--bootstrap=")
			args = args[1:]
		}
		if path == "" {
			return "", nil, false, &launch.UsageError{Flag: "bootstrap", Reason: "requires a nonempty value"}
		}
	}
	return path, nil, false, nil
}
func executeStartup(ctx context.Context, path string, call launch.Invocation) error {
	return executeBootstrap(ctx, path, standard.Graph, call)
}

// executeBootstrap owns only graph selection and execution, not host policy.
// The fallback is lazy: canceled calls and explicit files never evaluate it.
func executeBootstrap(ctx context.Context, path string, fallback func() map[string]any, call launch.Invocation) error {
	if ctx.Err() != nil {
		return launch.Execute(ctx, nil, call)
	}
	var graph map[string]any
	if path != "" {
		doc, err := configio.ReadFile(path)
		if err != nil {
			return err
		}
		graph, err = configio.Decode(doc)
		if err != nil {
			return err
		}
	} else {
		graph = fallback()
	}
	if graph == nil {
		return errors.New("pluginkit app: missing bootstrap graph")
	}
	return launch.Execute(ctx, graph, call)
}

func launchExitCode(err error, received func() bool) int {
	if err == nil {
		return 0
	}
	op, ok := err.(*build.OperationError)
	if !ok || op == nil {
		return 1
	}
	if len(op.CleanupErrors()) != 0 {
		return 1
	}
	if received() && op.CancellationOnly() {
		return 0
	}
	primary, ok := op.PrimaryError().(*build.Error)
	if ok && primary != nil && primary.Stage == build.StageUse {
		if usage, ok := primary.Err.(*launch.UsageError); ok && usage != nil {
			return 2
		}
	}
	return 1
}
