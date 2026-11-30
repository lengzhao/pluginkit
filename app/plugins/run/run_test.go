package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"sync/atomic"
	"testing"
)

type source struct {
	calls int
	path  string
	data  string
}

func (s *source) Load(_ context.Context, path string) (configio.Document, error) {
	s.calls++
	s.path = path
	return configio.Document{Data: []byte(s.data), Origin: path}, nil
}

type node struct{ closed *bool }

func (n *node) Run(context.Context) error   { return nil }
func (n *node) Close(context.Context) error { *n.closed = true; return nil }
func TestRunCommand(t *testing.T) {
	closed := false
	constructed := 0
	kind := fmt.Sprintf("test/run-command/%d", testKindID.Add(1))
	pluginkit.Register(kind, func() (*node, error) { constructed++; return &node{&closed}, nil })
	for _, tc := range []struct {
		args       []string
		root, path string
	}{{nil, "main", "config.yaml"}, {[]string{"--config", "custom.yaml", "--root", "entry"}, "entry", "custom.yaml"}} {
		s := &source{data: tc.root + ": {use: " + kind + "}"}
		c, err := New(struct{}{}, Deps{Source: s})
		if err != nil {
			t.Fatal(err)
		}
		closed = false
		if err := c.Execute(context.Background(), launch.Invocation{Args: tc.args, Out: &bytes.Buffer{}}); err != nil || s.calls != 1 || s.path != tc.path || !closed {
			t.Fatalf("err=%v source=%+v closed=%v", err, s, closed)
		}
	}
	for _, args := range [][]string{{"--help"}, {"--config", ""}, {"--root", ""}, {"--unknown", "SENSITIVE"}, {"extra"}} {
		s := &source{}
		c, _ := New(struct{}{}, Deps{Source: s})
		err := c.Execute(context.Background(), launch.Invocation{Args: args, Out: &bytes.Buffer{}})
		var usage *launch.UsageError
		if args[0] != "--help" && !errors.As(err, &usage) {
			t.Fatal(err)
		}
		if s.calls != 0 {
			t.Fatal("read before valid action")
		}
	}
	s := &source{data: "a: ["}
	c, _ := New(struct{}{}, Deps{Source: s})
	before := constructed
	if c.Execute(context.Background(), launch.Invocation{}) == nil || constructed != before {
		t.Fatal("invalid graph constructed")
	}
	s.calls = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Execute(ctx, launch.Invocation{}); !errors.Is(err, context.Canceled) || s.calls != 0 {
		t.Fatal(err, s.calls)
	}
}

type failedSource struct{ err error }

func (s failedSource) Load(context.Context, string) (configio.Document, error) {
	return configio.Document{}, s.err
}
func TestSourceUsageErrorIsLoadFailure(t *testing.T) {
	cause := &launch.UsageError{Reason: "internal source parsing"}
	c, _ := New(struct{}{}, Deps{Source: failedSource{cause}})
	err := c.Execute(context.Background(), launch.Invocation{})
	if _, direct := err.(*launch.UsageError); direct || !errors.Is(err, cause) {
		t.Fatalf("unqualified source failure: %v", err)
	}
}

var testKindID atomic.Uint64
