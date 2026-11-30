package cli

import (
	"bytes"
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/launch"
	"reflect"
	"strings"
	"testing"
)

type command struct {
	name   string
	called *int
	args   *[]string
}

func (c *command) Name() string { return c.name }
func (c *command) Help() string { return "usage: " + c.name }
func (c *command) Execute(_ context.Context, call launch.Invocation) error {
	*c.called++
	*c.args = call.Args
	return nil
}
func TestRouteCommands(t *testing.T) {
	for _, tc := range []struct {
		args, want []string
		count      int
		bad        bool
	}{
		{nil, nil, 1, false}, {[]string{"--config", "x"}, []string{"--config", "x"}, 1, false}, {[]string{"run", "--root", "x"}, []string{"--root", "x"}, 1, false},
		{[]string{"--", "run"}, []string{"--", "run"}, 1, false}, {[]string{"unknown"}, nil, 0, true},
		{[]string{"help"}, nil, 0, false}, {[]string{"help", "run"}, nil, 0, false}, {[]string{"help", "unknown"}, nil, 0, true}, {[]string{"help", "run", "extra"}, nil, 0, true},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			count := 0
			var got []string
			out := &bytes.Buffer{}
			router, err := New(Config{DefaultCommand: "run"}, Deps{Commands: []launch.Command{&command{"run", &count, &got}}})
			if err != nil {
				t.Fatal(err)
			}
			err = router.Execute(context.Background(), launch.Invocation{Args: tc.args, Out: out})
			var usage *launch.UsageError
			if errors.As(err, &usage) != tc.bad || count != tc.count || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("err=%v count=%d args=%v", err, count, got)
			}
			if count == 0 && !tc.bad && !strings.Contains(out.String(), "run") {
				t.Fatal("missing help")
			}
		})
	}
}
func TestValidateCommandTable(t *testing.T) {
	count := 0
	var args []string
	for _, names := range [][]string{{""}, {"-bad"}, {"help"}, {"run", "run"}, {"other"}} {
		deps := Deps{}
		for _, name := range names {
			deps.Commands = append(deps.Commands, &command{name, &count, &args})
		}
		if _, err := New(Config{DefaultCommand: "run"}, deps); err == nil {
			t.Fatal(names)
		}
	}
}
func TestHelpIsInert(t *testing.T) {
	count := 0
	var args []string
	router, err := New(Config{DefaultCommand: "run"}, Deps{Commands: []launch.Command{&command{"run", &count, &args}, &command{"manager", &count, &args}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"help"}, {"help", "manager"}} {
		if err := router.Execute(context.Background(), launch.Invocation{Args: args, Out: &bytes.Buffer{}}); err != nil {
			t.Fatal(err)
		}
	}
	if count != 0 {
		t.Fatal("help executed command")
	}
}
