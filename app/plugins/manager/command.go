// Package manager explicitly registers optional Manager startup plugins on import.
package manager

import (
	"context"
	"errors"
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

	cfg := serviceConfig{Addr: c.addr}
	if selection.ConfigSet {
		doc, err := commandutil.Load(ctx, c.source, selection.Path)
		if err != nil {
			return err
		}
		cfg.InitialYAML = doc.Data
		cfg.Origin = doc.Origin
		cfg.RootID = selection.RootID
	}
	return build.WithInstance(ctx, build.InstanceInfo{ID: "manager", Use: ServiceKind}, func() (*service, error) { return newService(cfg) }, func(scope context.Context, root *service) error { return root.Run(scope) })
}
