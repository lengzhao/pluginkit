package app

import (
	"context"
	"errors"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

// Options selects the application root by its resolved instance ID.
type Options struct{ RootID string } // Empty RootID means "main".

// Run prepares, invokes and closes one fresh root-reachable graph. It performs
// no file access, argument parsing, logging, or signal handling. A nil ctx is
// invalid. The root must finish resource-using work before returning. Managed
// failures expose the outer *build.OperationError through errors.As.
func Run(ctx context.Context, graph map[string]any, opts Options) error {
	if ctx == nil {
		return &phaseError{phase: "arguments", err: errors.New("nil context")}
	}
	if opts.RootID == "" {
		opts.RootID = "main"
	}
	err := build.WithRoot[pluginkit.Runnable](ctx, graph, opts.RootID, func(scope context.Context, root pluginkit.Runnable) error { return root.Run(scope) })
	if err == nil {
		return nil
	}
	return &phaseError{phase: "operation", err: err}
}
