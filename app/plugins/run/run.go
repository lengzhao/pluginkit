// Package run provides the standard application command without registration side effects.
package run

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/plugins/internal/commandutil"
	"github.com/lengzhao/pluginkit/build"
)

const Kind = "pluginkit/command/run"

type Deps struct {
	Source launch.Source `json:"source"`
}
type command struct{ source launch.Source }

func New(_ struct{}, deps Deps) (launch.Command, error) {
	if deps.Source == nil {
		return nil, errors.New("run requires source")
	}
	return &command{deps.Source}, nil
}
func (*command) Name() string { return "run" }
func (*command) Help() string {
	return "usage: app run [--config path] [--root id]\ndefaults: config.yaml, main"
}
func (c *command) Execute(ctx context.Context, call launch.Invocation) error {
	selection, help, err := commandutil.Parse(ctx, call, commandutil.Options{Name: c.Name(), Help: c.Help(), DefaultConfig: "config.yaml"})
	if err != nil || help {
		return err
	}

	doc, err := commandutil.Load(ctx, c.source, selection.Path)
	if err != nil {
		return err
	}
	graph, err := configio.Decode(doc)
	if err != nil {
		return err
	}
	return build.WithRoot[pluginkit.Runnable](ctx, graph, selection.RootID, func(scope context.Context, root pluginkit.Runnable) error { return root.Run(scope) })
}
