// Package run provides the standard application command without registration side effects.
package run

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/build"
	"io"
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
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "config.yaml", "configuration path")
	root := fs.String("root", "main", "root ID")
	if err := fs.Parse(call.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(call.Out, c.Help())
			return err
		}
		return &launch.UsageError{Reason: "invalid run arguments"}
	}
	if *path == "" || *root == "" || fs.NArg() != 0 {
		return &launch.UsageError{Reason: "config and root must be nonempty; positional arguments are not supported"}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	doc, err := c.source.Load(ctx, *path)
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	graph, err := configio.Decode(doc)
	if err != nil {
		return err
	}
	return build.WithRoot[pluginkit.Runnable](ctx, graph, *root, func(scope context.Context, root pluginkit.Runnable) error { return root.Run(scope) })
}
