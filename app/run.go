package app

import (
	"context"
	"errors"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
	"github.com/lengzhao/pluginkit/config"
)

// Options selects the application root by its resolved instance ID.
type Options struct {
	RootID string // Empty means "main".
}

// Run builds, prepares, runs and closes one root-reachable graph. It performs no
// file access, process argument parsing, logging, or signal handling. A nil ctx
// is invalid. The root must finish its business goroutines before returning;
// cancellation does not close dependencies while Run is still using them.
func Run(ctx context.Context, graph map[string]any, opts Options) (err error) {
	if ctx == nil {
		return &phaseError{phase: "arguments", err: errors.New("nil context")}
	}
	if opts.RootID == "" {
		opts.RootID = "main"
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	runtime, openErr := build.Open[pluginkit.Runnable](runCtx, graph, opts.RootID)
	if openErr != nil {
		return &phaseError{phase: "open", err: openErr}
	}
	defer func() {
		cancel()
		if closeErr := runtime.Close(); closeErr != nil {
			err = errors.Join(err, &phaseError{phase: "close", err: closeErr})
		}
	}()
	// Open validated the root definition. Use the same config parser for its
	// kind so typed PluginUse and map definitions have identical diagnostics.
	fields, parseErr := config.Parse(map[string]any{opts.RootID: graph[opts.RootID]})
	kind := ""
	if parseErr == nil && len(fields) == 1 && len(fields[0].Uses) == 1 {
		kind = fields[0].Uses[0].Use
	}
	var failureContext error
	called := false
	err = runtime.Use(runCtx, func(root pluginkit.Runnable) error {
		called = true
		runErr := root.Run(runCtx)
		failureContext = runCtx.Err()
		return runErr
	})
	if !called {
		failureContext = runCtx.Err()
	}
	if err == nil {
		err = failureContext
	}
	if err != nil {
		err = &phaseError{phase: "run", err: err, contextErr: failureContext, id: opts.RootID, use: kind}
	}
	return err
}
