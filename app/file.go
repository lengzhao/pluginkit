package app

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/configio"
)

// RunFile loads exactly one YAML (or JSON) object from path and calls Run.
// It does not discover, merge, interpolate, watch, or reload configuration.
func RunFile(ctx context.Context, path string, opts Options) error {
	if ctx == nil {
		return &phaseError{phase: "arguments", err: errors.New("nil context")}
	}
	if err := ctx.Err(); err != nil {
		return Run(ctx, nil, opts)
	}
	graph, err := loadGraph(path)
	if err != nil {
		return err
	}
	return Run(ctx, graph, opts)
}
func loadGraph(path string) (map[string]any, error) {
	doc, err := configio.ReadFile(path)
	if err != nil {
		return nil, &phaseError{phase: "load", err: err}
	}
	graph, err := configio.Decode(doc)
	if err != nil {
		var diagnostic *configio.ParseError
		errors.As(err, &diagnostic)
		return nil, &phaseError{phase: "parse", err: diagnostic.Unwrap(), diagnostic: diagnostic}
	}
	return graph, nil
}
