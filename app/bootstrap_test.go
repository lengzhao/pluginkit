package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	"github.com/lengzhao/pluginkit/app/presets/standard"
	"github.com/lengzhao/pluginkit/build"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBootstrapPrefix(t *testing.T) {
	for _, tc := range []struct {
		args      []string
		path      string
		rest      []string
		help, bad bool
	}{
		{args: []string{"--bootstrap", "boot", "run"}, path: "boot", rest: []string{"run"}},
		{args: []string{"--bootstrap=boot", "help"}, path: "boot", rest: []string{"help"}},
		{args: []string{"--config", "--bootstrap"}, rest: []string{"--config", "--bootstrap"}},
		{args: []string{"--", "--bootstrap", "boot"}, rest: []string{"--", "--bootstrap", "boot"}},
		{args: []string{"--bootstrap", "missing", "--help"}, path: "missing", help: true},
		{args: []string{"-h"}, help: true}, {args: []string{"--bootstrap"}, bad: true}, {args: []string{"--bootstrap="}, bad: true},
		{args: []string{"--bootstrap", "a", "--bootstrap=b"}, bad: true},
	} {
		path, rest, help, err := parseBootstrapPrefix(tc.args)
		if (err != nil) != tc.bad {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !tc.bad && (path != tc.path || help != tc.help || !reflect.DeepEqual(rest, tc.rest)) {
			t.Fatalf("%v => %q %v %v", tc.args, path, rest, help)
		}
	}
	var out, stderr bytes.Buffer
	if code := runCLI([]string{"--bootstrap", "does-not-exist", "--help"}, &out, &stderr); code != 0 || stderr.Len() != 0 || out.Len() == 0 {
		t.Fatal(code, out.String(), stderr.String())
	}
}

type launchFixture struct {
	use      func(context.Context) error
	closeErr error
}

func (f *launchFixture) Execute(ctx context.Context, _ launch.Invocation) error { return f.use(ctx) }
func (f *launchFixture) Close(context.Context) error                            { return f.closeErr }
func TestLaunchExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		use      func(context.Context) error
		closeErr error
		signal   bool
		want     int
	}{
		{"success", func(context.Context) error { return nil }, nil, false, 0},
		{"usage", func(context.Context) error { return &launch.UsageError{Reason: "bad arguments"} }, nil, false, 2},
		{"usage cleanup", func(context.Context) error { return &launch.UsageError{Reason: "bad arguments"} }, errors.New("cleanup"), false, 1},
		{"nested usage", func(ctx context.Context) error {
			return build.WithRoot[any](ctx, map[string]any{"x": map[string]any{"use": "test/exit-value"}}, "x", func(context.Context, any) error { return &launch.UsageError{Reason: "business usage"} })
		}, nil, false, 1},
		{"self cancel", func(context.Context) error { return context.Canceled }, nil, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := registerStartupTest(t, func() (*launchFixture, error) { return &launchFixture{tc.use, tc.closeErr}, nil })
			err := launch.Execute(context.Background(), map[string]any{"bootstrap": map[string]any{"use": kind}}, launch.Invocation{})
			if got := launchExitCode(err, func() bool { return tc.signal }); got != tc.want {
				t.Fatalf("%v: %d want %d", err, got, tc.want)
			}
		})
	}
}
func init() { pluginkit.Register("test/exit-value", func() (int, error) { return 1, nil }) }
func TestBootstrapFileFailuresAndBusinessUsage(t *testing.T) {
	for _, path := range []string{"not-found", writeConfig(t, "bootstrap: ["), writeConfig(t, "bootstrap: {use: missing}"), writeConfig(t, "main: {use: missing}")} {
		var out, stderr bytes.Buffer
		if code := runCLI([]string{"--bootstrap", path}, &out, &stderr); code != 1 || strings.Count(stderr.String(), "pluginkit app") != 1 {
			t.Fatalf("%d %s", code, stderr.String())
		}
	}
	f := newFixture()
	f.run = func(*testNode, context.Context) error { return &launch.UsageError{Reason: "business failure"} }
	var out, stderr bytes.Buffer
	if code := runCLI([]string{"run", "--config", writeConfig(t, fmt.Sprintf("main: {use: %s}", f.kind))}, &out, &stderr); code != 1 {
		t.Fatal(code, stderr.String())
	}
}

func TestLaunchCancellationAndInitializationClassification(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := executeStartup(ctx, "definitely-not-readable", launch.Invocation{})
	if got := launchExitCode(err, func() bool { return true }); got != 0 {
		t.Fatal(got, err)
	}
	if got := launchExitCode(err, func() bool { return false }); got != 1 {
		t.Fatal(got, err)
	}
	deadline, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	if got := launchExitCode(launch.Execute(deadline, nil, launch.Invocation{}), func() bool { return true }); got != 1 {
		t.Fatal("deadline became graceful", got)
	}
	kind := registerStartupTest(t, func() (launch.Launcher, error) { return nil, &launch.UsageError{Reason: "constructor failure"} })
	err = launch.Execute(context.Background(), map[string]any{"bootstrap": map[string]any{"use": kind}}, launch.Invocation{})
	if got := launchExitCode(err, func() bool { return false }); got != 1 {
		t.Fatal(got, err)
	}
}

type loadFailureSource struct{ err error }

func (s loadFailureSource) Load(context.Context, string) (configio.Document, error) {
	return configio.Document{}, s.err
}
func TestSourceFailureExitCode(t *testing.T) {
	cause := &launch.UsageError{Reason: "source internal failure"}
	kind := registerStartupTest(t, func() (loadFailureSource, error) { return loadFailureSource{cause}, nil })
	standard.Register()
	graph := standard.Graph()
	graph["files"] = map[string]any{"use": kind}
	err := launch.Execute(context.Background(), graph, launch.Invocation{})
	if got := launchExitCode(err, func() bool { return false }); got != 1 || !errors.Is(err, cause) {
		t.Fatalf("code=%d err=%v", got, err)
	}
}

func registerStartupTest(t *testing.T, constructor any) string {
	t.Helper()
	kind := fmt.Sprintf("test/startup/%s/%d", t.Name(), fixtureID.Add(1))
	pluginkit.Register(kind, constructor)
	return kind
}
