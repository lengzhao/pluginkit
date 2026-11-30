// Package manager explicitly registers optional Manager startup plugins on import.
package manager

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/plugins/internal/commandutil"
	"github.com/lengzhao/pluginkit/build"
)

const Kind = "pluginkit/command/manager"
const ServiceKind = "pluginkit/service/manager"

type Config struct {
	Addr string `json:"addr"`
}
type Deps struct {
	Source launch.Source `json:"source"`
}
type command struct {
	addr   string
	source launch.Source
}

func New(cfg Config, deps Deps) (launch.Command, error) {
	if deps.Source == nil {
		return nil, errors.New("manager requires source")
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	return &command{cfg.Addr, deps.Source}, nil
}
func (*command) Name() string { return "manager" }
func (*command) Help() string {
	return "usage: app manager [--config path] [--root id]\nwithout --config: empty workspace; default root: main"
}
func (c *command) Execute(ctx context.Context, call launch.Invocation) error {
	selection, help, err := commandutil.Parse(ctx, call, commandutil.Options{Name: c.Name(), Help: c.Help(), ConfigOptional: true})
	if err != nil || help {
		return err
	}

	cfg := map[string]any{"addr": c.addr}
	if selection.ConfigSet {
		doc, err := commandutil.Load(ctx, c.source, selection.Path)
		if err != nil {
			return err
		}
		cfg["initialYAML"] = doc.Data
		cfg["origin"] = doc.Origin
		cfg["rootID"] = selection.RootID
	}
	graph := map[string]any{"manager": map[string]any{"use": ServiceKind, "config": cfg}}
	return build.WithRoot[pluginkit.Runnable](ctx, graph, "manager", func(scope context.Context, root pluginkit.Runnable) error { return root.Run(scope) })
}
