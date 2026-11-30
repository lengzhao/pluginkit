// Package manager explicitly registers optional Manager startup plugins on import.
package manager

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/build"
	"io"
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
	fs := flag.NewFlagSet("manager", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", "initial configuration path")
	root := fs.String("root", "main", "selected root ID")
	if err := fs.Parse(call.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(call.Out, c.Help())
			return err
		}
		return &launch.UsageError{Reason: "invalid manager arguments"}
	}
	explicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicit = true
		}
	})
	if fs.NArg() != 0 || *root == "" || (explicit && *path == "") {
		return &launch.UsageError{Reason: "config and root must be nonempty; positional arguments are not supported"}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg := map[string]any{"addr": c.addr}
	if explicit {
		doc, err := c.source.Load(ctx, *path)
		if err != nil {
			return fmt.Errorf("load configuration: %w", err)
		}
		cfg["initialYAML"] = doc.Data
		cfg["origin"] = doc.Origin
		cfg["rootID"] = *root
	}
	graph := map[string]any{"manager": map[string]any{"use": ServiceKind, "config": cfg}}
	return build.WithRoot[pluginkit.Runnable](ctx, graph, "manager", func(scope context.Context, root pluginkit.Runnable) error { return root.Run(scope) })
}
