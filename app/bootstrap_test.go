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

func TestFinishStartup(t *testing.T) {
	for _, tc := range []struct {
		name                                             string
		args                                             []string
		business, cancelRun, lateCancel, cleanup, signal bool
		want                                             int
	}{
		{name: "success"},
		{name: "usage", args: []string{"--unknown"}, want: 2},
		{name: "business", business: true, want: 1},
		{name: "signal cancellation", cancelRun: true, signal: true},
		{name: "self cancellation", cancelRun: true, want: 1},
		{name: "cancellation cleanup failure", cancelRun: true, signal: true, cleanup: true, want: 1},
		{name: "late cancellation", business: true, lateCancel: true, signal: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := newFixture()
			f.run = func(_ *testNode, ctx context.Context) error {
				if tc.cancelRun {
					cancel()
					return ctx.Err()
				}
				if tc.business {
					return errBusiness
				}
				return nil
			}
			f.close = func(*testNode, context.Context) error {
				if tc.lateCancel {
					cancel()
				}
				if tc.cleanup {
					return errCleanup
				}
				return nil
			}
			args := tc.args
			if args == nil {
				args = []string{"--config", writeConfig(t, "main: {use: "+f.kind+"}")}
			}
			standard.Register()
			var stdout, stderr bytes.Buffer
			err := executeStartup(ctx, "", launch.Invocation{Args: args, Out: &stdout, Err: &stderr})
			got := finishStartup(err, func() bool { return tc.signal && ctx.Err() != nil }, &stderr)
			if got != tc.want {
				t.Fatalf("exit=%d want=%d err=%v", got, tc.want, err)
			}
			if got == 0 {
				if stderr.Len() != 0 {
					t.Fatal("successful exit printed error", stderr.String())
				}
			} else if strings.Count(stderr.String(), "pluginkit app") != 1 {
				t.Fatal("missing/duplicate final error", stderr.String())
			}
			if tc.business && !strings.Contains(stderr.String(), errBusiness.Error()) {
				t.Fatal("business cause missing", stderr.String())
			}
			if tc.cleanup && !strings.Contains(stderr.String(), errCleanup.Error()) {
				t.Fatal("cleanup cause missing", stderr.String())
			}
		})
	}
}

func TestBootstrapExecutorsPreserveEarlyCancellationAndFileScope(t *testing.T) {
	standard.Register()
	fallbackKind := registerStartupTest(t, func() (launch.Launcher, error) { t.Fatal("file execution constructed fallback graph"); return nil, nil })
	fallback := map[string]any{"bootstrap": map[string]any{"use": fallbackKind}}
	executors := map[string]func(context.Context, string, launch.Invocation) error{
		"default": executeStartup,
		"profile": func(ctx context.Context, path string, call launch.Invocation) error {
			return executeProfile(ctx, path, fallback, call)
		},
	}
	for name, execute := range executors {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err := execute(ctx, "file-must-not-be-read", launch.Invocation{})
			var op *build.OperationError
			if !errors.As(err, &op) || !op.CancellationOnly() || !errors.Is(err, context.Canceled) {
				t.Fatal("IO or fallback took precedence over cancellation", err)
			}
			var events []string
			business, cleanup := errors.New("business"), errors.New("cleanup")
			kind := registerStartupTest(t, func() (*profileLauncher, error) {
				events = append(events, "new")
				return &profileLauncher{events: &events, execute: func(context.Context, launch.Invocation) error { return business }, closeErr: cleanup}, nil
			})
			path := writeConfig(t, fmt.Sprintf("bootstrap: {use: %s}\n", kind))
			err = execute(context.Background(), path, launch.Invocation{})
			if !errors.Is(err, business) || !errors.Is(err, cleanup) || !reflect.DeepEqual(events, []string{"new", "prepare", "execute", "close"}) {
				t.Fatalf("file/scope changed: %v %v", err, events)
			}
		})
	}
	if err := executeProfile(context.Background(), "", nil, launch.Invocation{}); err == nil || err.Error() != "pluginkit app: missing bootstrap graph" {
		t.Fatal("nil fallback diagnostic changed", err)
	}
}

func TestBootstrapFallbackEvaluatedOnlyWhenSelected(t *testing.T) {
	for _, mode := range []string{"canceled", "deadline", "file", "missing file", "invalid file", "fallback"} {
		t.Run(mode, func(t *testing.T) {
			calls, runs := 0, 0
			kind := registerStartupTest(t, func() (*launchFixture, error) {
				return &launchFixture{use: func(context.Context) error { runs++; return nil }}, nil
			})
			fallback := func() map[string]any { calls++; return map[string]any{"bootstrap": map[string]any{"use": kind}} }
			ctx := context.Background()
			path := ""
			switch mode {
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "deadline":
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			case "file":
				path = writeConfig(t, fmt.Sprintf("bootstrap: {use: %s}\n", kind))
			case "missing file":
				path = "missing-fallback-evaluation-fixture.yaml"
			case "invalid file":
				path = writeConfig(t, "bootstrap: [")
			}
			err := executeBootstrap(ctx, path, fallback, launch.Invocation{})
			wantCalls, wantRuns := 0, 0
			if mode == "fallback" {
				wantCalls = 1
			}
			if mode == "file" || mode == "fallback" {
				wantRuns = 1
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("expected canceled or file error")
			}
			if calls != wantCalls || runs != wantRuns {
				t.Fatalf("mode=%s fallback calls=%d want=%d runs=%d want=%d", mode, calls, wantCalls, runs, wantRuns)
			}
		})
	}
}
