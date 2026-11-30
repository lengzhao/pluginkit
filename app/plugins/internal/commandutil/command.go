// Package commandutil contains private steps shared by built-in commands.
package commandutil

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"io"
)

type Options struct {
	Name, Help, DefaultConfig string
	ConfigOptional            bool
}
type Selection struct {
	Path, RootID string
	ConfigSet    bool
}

// Parse handles only command-local flags. The bool reports completed help.
// Parameter errors/help take precedence over cancellation, matching both commands.
func Parse(ctx context.Context, call launch.Invocation, opts Options) (Selection, bool, error) {
	fs := flag.NewFlagSet(opts.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", opts.DefaultConfig, "configuration path")
	root := fs.String("root", "main", "root ID")
	if err := fs.Parse(call.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(call.Out, opts.Help)
			return Selection{}, true, err
		}
		return Selection{}, false, &launch.UsageError{Reason: "invalid " + opts.Name + " arguments"}
	}
	explicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicit = true
		}
	})
	if fs.NArg() != 0 || *root == "" || (*path == "" && (!opts.ConfigOptional || explicit)) {
		return Selection{}, false, &launch.UsageError{Reason: "config and root must be nonempty; positional arguments are not supported"}
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, false, err
	}
	return Selection{Path: *path, RootID: *root, ConfigSet: explicit}, false, nil
}

// Load preserves source error provenance without turning it into a CLI usage error.
func Load(ctx context.Context, source launch.Source, path string) (configio.Document, error) {
	doc, err := source.Load(ctx, path)
	if err != nil {
		return configio.Document{}, fmt.Errorf("load configuration: %w", err)
	}
	return doc, nil
}
