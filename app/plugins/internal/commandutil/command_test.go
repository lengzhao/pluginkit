package commandutil

import (
	"bytes"
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name                string
		optional            bool
		args                []string
		canceled            bool
		want                Selection
		help, usage, cancel bool
	}{
		{name: "run default", want: Selection{Path: "config.yaml", RootID: "main"}},
		{name: "manager empty", optional: true, want: Selection{RootID: "main"}},
		{name: "explicit", args: []string{"--config=x", "--root", "entry"}, want: Selection{Path: "x", RootID: "entry", ConfigSet: true}},
		{name: "manager explicit", optional: true, args: []string{"--config=x"}, want: Selection{Path: "x", RootID: "main", ConfigSet: true}},
		{name: "empty run", args: []string{"--config="}, usage: true},
		{name: "empty manager", optional: true, args: []string{"--config="}, usage: true},
		{name: "empty root", optional: true, args: []string{"--root="}, usage: true},
		{name: "help", args: []string{"--help"}, help: true},
		{name: "help before cancellation", args: []string{"-h"}, canceled: true, help: true},
		{name: "flag value help", args: []string{"--config", "--help"}, want: Selection{Path: "--help", RootID: "main", ConfigSet: true}},
		{name: "bootstrap as value", args: []string{"--config", "--bootstrap"}, want: Selection{Path: "--bootstrap", RootID: "main", ConfigSet: true}},
		{name: "terminator", args: []string{"--"}, want: Selection{Path: "config.yaml", RootID: "main"}},
		{name: "positional after terminator", args: []string{"--", "--help"}, usage: true},
		{name: "unknown secret", args: []string{"--SENSITIVE_VALUE"}, usage: true},
		{name: "missing value", args: []string{"--config"}, usage: true},
		{name: "usage before cancellation", args: []string{"--unknown"}, canceled: true, usage: true},
		{name: "cancellation", canceled: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			opts := Options{Name: "run", Help: "usage: command", DefaultConfig: "config.yaml"}
			if tc.optional {
				opts.Name = "manager"
				opts.DefaultConfig = ""
				opts.ConfigOptional = true
			}
			var out bytes.Buffer
			got, help, err := Parse(ctx, launch.Invocation{Args: tc.args, Out: &out}, opts)
			var usage *launch.UsageError
			if (err != nil) != (tc.usage || tc.cancel) || errors.As(err, &usage) != tc.usage || errors.Is(err, context.Canceled) != tc.cancel || help != tc.help {
				t.Fatalf("selection=%+v help=%v err=%v", got, help, err)
			}
			if err == nil && !help && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%+v want=%+v", got, tc.want)
			}
			if tc.help && out.String() != "usage: command\n" {
				t.Fatal(out.String())
			}
			if err != nil && strings.Contains(err.Error(), "SENSITIVE_VALUE") {
				t.Fatal("unsafe flag diagnostic", err)
			}
		})
	}
}

type brokenWriter struct{ err error }

func (w brokenWriter) Write([]byte) (int, error) { return 0, w.err }
func TestHelpWriteFailure(t *testing.T) {
	boom := errors.New("output failed")
	_, help, err := Parse(context.Background(), launch.Invocation{Args: []string{"--help"}, Out: brokenWriter{boom}}, Options{Name: "run", Help: "usage"})
	if !help || !errors.Is(err, boom) {
		t.Fatal(help, err)
	}
}

type source struct {
	err  error
	ctx  context.Context
	path string
}

func (s *source) Load(ctx context.Context, path string) (configio.Document, error) {
	s.ctx = ctx
	s.path = path
	return configio.Document{Data: []byte("data"), Origin: "memory://doc"}, s.err
}
func TestLoad(t *testing.T) {
	cause := &launch.UsageError{Reason: "source failed"}
	s := &source{err: cause}
	ctx := context.Background()
	_, err := Load(ctx, s, "selected")
	var usage *launch.UsageError
	if _, direct := err.(*launch.UsageError); direct || !errors.As(err, &usage) || usage != cause || !errors.Is(err, cause) {
		t.Fatal(err)
	}
	s.err = nil
	doc, err := Load(ctx, s, "selected")
	if err != nil || s.ctx != ctx || s.path != "selected" || string(doc.Data) != "data" || doc.Origin != "memory://doc" {
		t.Fatal(doc, err)
	}
}
