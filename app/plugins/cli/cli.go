// Package cli provides an inert command router; registration is explicit.
package cli

import (
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit/app/launch"
	"strings"
)

const Kind = "pluginkit/app/cli"

type Config struct {
	DefaultCommand string `json:"defaultCommand"`
}
type Deps struct {
	Commands []launch.Command `json:"commands"`
}
type router struct {
	defaultName string
	commands    map[string]launch.Command
	names       []string
}

func New(cfg Config, deps Deps) (launch.Launcher, error) {
	r := &router{defaultName: cfg.DefaultCommand, commands: map[string]launch.Command{}}
	for _, c := range deps.Commands {
		if c == nil {
			return nil, errors.New("nil command")
		}
		name := c.Name()
		if name == "" || strings.HasPrefix(name, "-") || name == "help" {
			return nil, errors.New("invalid or reserved command name")
		}
		if _, ok := r.commands[name]; ok {
			return nil, errors.New("duplicate command name")
		}
		r.commands[name] = c
		r.names = append(r.names, name)
	}
	if _, ok := r.commands[cfg.DefaultCommand]; !ok {
		return nil, errors.New("default command is not configured")
	}
	return r, nil
}
func (r *router) Execute(ctx context.Context, call launch.Invocation) error {
	name := r.defaultName
	if len(call.Args) > 0 {
		arg := call.Args[0]
		if arg == "help" || arg == "--help" || arg == "-h" {
			return r.help(call)
		}
		if !strings.HasPrefix(arg, "-") {
			name = arg
			call.Args = call.Args[1:]
		}
	}
	command, ok := r.commands[name]
	if !ok {
		return &launch.UsageError{Reason: "unknown command"}
	}
	if len(call.Args) == 1 && (call.Args[0] == "--help" || call.Args[0] == "-h") {
		_, err := fmt.Fprintln(call.Out, command.Help())
		return err
	}
	return command.Execute(ctx, call)
}
func (r *router) help(call launch.Invocation) error {
	if len(call.Args) > 2 {
		return &launch.UsageError{Reason: "help accepts at most one command"}
	}
	if len(call.Args) == 2 {
		c, ok := r.commands[call.Args[1]]
		if !ok {
			return &launch.UsageError{Reason: "unknown help command"}
		}
		_, err := fmt.Fprintln(call.Out, c.Help())
		return err
	}
	_, err := fmt.Fprintf(call.Out, "usage: app [command] [options]\ncommands: %s, help\ndefault: %s\n", strings.Join(r.names, ", "), r.defaultName)
	return err
}
