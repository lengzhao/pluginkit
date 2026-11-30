package app

import (
	"context"
	"errors"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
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
	id, kind := runtime.RootInfo()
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
		err = &phaseError{phase: "run", err: err, contextErr: failureContext, id: id, use: kind}
	}
	return err
}
