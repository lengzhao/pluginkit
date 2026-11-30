// Package launch defines composable startup protocols without process ownership.
package launch

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/build"
	"io"
	"strings"
)

// Invocation borrows streams from its host. Plugins must not close them.
type Invocation struct {
	Args []string
	In   io.Reader
	Out  io.Writer
	Err  io.Writer
}

// Launcher selects and performs a startup action.
type Launcher interface {
	Execute(context.Context, Invocation) error
}

// Command exposes inert metadata and performs only its selected action.
type Command interface {
	Name() string
	Help() string
	Execute(context.Context, Invocation) error
}

// Source returns an owned stable byte snapshot. It does not decode or write.
type Source interface {
	Load(context.Context, string) (configio.Document, error)
}

// Execute owns one bootstrap scope. It never handles signals, prints errors or exits.
func Execute(ctx context.Context, bootstrap map[string]any, call Invocation) error {
	if ctx == nil {
		return errors.New("pluginkit launch: nil context")
	}
	call = normalizeInvocation(call)
	return build.WithRoot[Launcher](ctx, bootstrap, "bootstrap", func(scope context.Context, root Launcher) error { return root.Execute(scope, call) })
}

func normalizeInvocation(call Invocation) Invocation {
	call.Args = append([]string(nil), call.Args...)
	if call.In == nil {
		call.In = strings.NewReader("")
	}
	if call.Out == nil {
		call.Out = io.Discard
	}
	if call.Err == nil {
		call.Err = io.Discard
	}
	return call
}
