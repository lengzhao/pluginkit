package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
	"github.com/lengzhao/pluginkit/config"
)

var fixtureID atomic.Int64
var errBusiness = errors.New("business failed")
var errCleanup = errors.New("cleanup failed")

type nodeConfig struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}
type nodeDeps struct {
	Children []*testNode `json:"children,omitempty"`
}
type testNode struct {
	cfg    nodeConfig
	deps   nodeDeps
	f      *fixture
	runCtx context.Context
}
type fixture struct {
	mu        sync.Mutex
	events    []string
	prepare   func(*testNode, context.Context) error
	run       func(*testNode, context.Context) error
	close     func(*testNode, context.Context) error
	construct func(nodeConfig) error
	kind      string
}

func (f *fixture) event(s string) { f.mu.Lock(); defer f.mu.Unlock(); f.events = append(f.events, s) }
func (f *fixture) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}
func newFixture() *fixture {
	f := &fixture{kind: fmt.Sprintf("test/app/%d", fixtureID.Add(1))}
	pluginkit.Register(f.kind, func(c nodeConfig, d nodeDeps) (*testNode, error) {
		f.event("new:" + c.Name)
		if f.construct != nil {
			if err := f.construct(c); err != nil {
				return nil, err
			}
		}
		return &testNode{cfg: c, deps: d, f: f}, nil
	})
	return f
}
func (f *fixture) def(name string) map[string]any {
	return map[string]any{"use": f.kind, "config": map[string]any{"name": name}}
}
func (n *testNode) Prepare(ctx context.Context) error {
	n.f.event("prepare:" + n.cfg.Name)
	if n.f.prepare != nil {
		return n.f.prepare(n, ctx)
	}
	return nil
}
func (n *testNode) Run(ctx context.Context) error {
	n.runCtx = ctx
	n.f.event("run:" + n.cfg.Name)
	if n.f.run != nil {
		return n.f.run(n, ctx)
	}
	return nil
}
func (n *testNode) Close(ctx context.Context) error {
	n.f.event("close:" + n.cfg.Name)
	if n.f.close != nil {
		return n.f.close(n, ctx)
	}
	return nil
}
func TestRunRootSelection(t *testing.T) {
	for _, tc := range []struct {
		name, key, id, root string
		wantErr             bool
	}{
		{"default", "main", "", "", false}, {"explicit", "app", "", "app", false},
		{"explicit id ignored", "main", "renamed", "", false}, {"id does not alias", "main", "renamed", "renamed", true},
		{"no guessing", "app", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			d := f.def("root")
			if tc.id != "" {
				d["id"] = tc.id
			}
			err := Run(context.Background(), map[string]any{tc.key: d, "unused": f.def("unused")}, Options{RootID: tc.root})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v", err)
			}
			if !tc.wantErr && !reflect.DeepEqual(f.snapshot(), []string{"new:root", "prepare:root", "run:root", "close:root"}) {
				t.Fatal(f.snapshot())
			}
		})
	}
	t.Run("invalid roots", func(t *testing.T) {
		kind := fmt.Sprintf("test/app/invalid/%d", fixtureID.Add(1))
		pluginkit.Register(kind, func() (string, error) { return "wrong", nil })
		nilKind := kind + "/nil"
		pluginkit.Register(nilKind, func() (*testNode, error) { return nil, nil })
		for _, k := range []string{kind, nilKind, "test/app/unregistered"} {
			if err := Run(context.Background(), map[string]any{"main": map[string]any{"use": k}}, Options{}); err == nil {
				t.Fatal("accepted", k)
			}
		}
	})
	t.Run("invalid context", func(t *testing.T) {
		f := newFixture()
		g := map[string]any{"main": f.def("root")}
		if Run(nil, g, Options{}) == nil {
			t.Fatal("accepted nil context")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := Run(ctx, g, Options{}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if len(f.snapshot()) != 0 {
			t.Fatal(f.snapshot())
		}
	})
}
func TestRunLifecycle(t *testing.T) {
	f := newFixture()
	root := f.def("root")
	root["deps"] = map[string]any{"children": []any{"shared", "shared", f.def("inline")}}
	f.close = func(n *testNode, ctx context.Context) error {
		if ctx.Err() != nil {
			t.Errorf("canceled cleanup context: %v", ctx.Err())
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < 4*time.Second || time.Until(deadline) > 5*time.Second {
			t.Error("cleanup deadline", deadline)
		}
		if n.cfg.Name == "root" && n.runCtx.Err() != context.Canceled {
			t.Error("run context not canceled before cleanup")
		}
		return nil
	}
	err := Run(context.Background(), map[string]any{"main": root, "shared": f.def("shared")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Independent sibling order may differ, but every dependency precedes the root,
	// and Close reverses the actual construction order.
	events := f.snapshot()
	var names []string
	for _, e := range events {
		if len(e) > 4 && e[:4] == "new:" {
			names = append(names, e[4:])
		}
	}
	if len(names) != 3 || names[2] != "root" {
		t.Fatal(events)
	}
	want := []string{}
	for _, name := range names {
		want = append(want, "new:"+name, "prepare:"+name)
	}
	want = append(want, "run:root")
	for i := len(names) - 1; i >= 0; i-- {
		want = append(want, "close:"+names[i])
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("got %v want %v", events, want)
	}
}
func TestRunFailureCleanup(t *testing.T) {
	for _, stage := range []string{"construct", "prepare", "run", "cancel", "cancel nil", "mixed", "close continue"} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch stage {
			case "construct":
				f.construct = func(c nodeConfig) error {
					if c.Name == "root" {
						return errBusiness
					}
					return nil
				}
			case "prepare":
				f.prepare = func(n *testNode, _ context.Context) error {
					if n.cfg.Name == "root" {
						return errBusiness
					}
					return nil
				}
			case "run":
				f.run = func(*testNode, context.Context) error { return errBusiness }
			case "cancel":
				f.run = func(_ *testNode, c context.Context) error { cancel(); return c.Err() }
			case "cancel nil":
				f.run = func(*testNode, context.Context) error { cancel(); return nil }
			case "mixed":
				f.run = func(*testNode, context.Context) error { return errBusiness }
				f.close = func(*testNode, context.Context) error { return errCleanup }
			case "close continue":
				f.close = func(*testNode, context.Context) error { return errCleanup }
			}
			root := f.def("root")
			root["deps"] = map[string]any{"children": []any{f.def("child")}}
			err := Run(ctx, map[string]any{"main": root}, Options{})
			if err == nil {
				t.Fatal("missing error")
			}
			if stage == "cancel" || stage == "cancel nil" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if stage != "close continue" && !errors.Is(err, errBusiness) {
				t.Fatal(err)
			}
			if (stage == "mixed" || stage == "close continue") && !errors.Is(err, errCleanup) {
				t.Fatal(err)
			}
			es := f.snapshot()
			if es[len(es)-1] != "close:child" {
				t.Fatal(es)
			}
			if stage != "construct" && es[len(es)-2] != "close:root" {
				t.Fatal(es)
			}
		})
	}
}
func TestRunWaitsBeforeClose(t *testing.T) {
	f := newFixture()
	entered := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.run = func(_ *testNode, c context.Context) error {
		close(entered)
		<-c.Done()
		close(canceled)
		<-release
		return c.Err()
	}
	go func() { done <- Run(ctx, map[string]any{"main": f.def("root")}, Options{}) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Run not entered")
	}
	cancel()
	<-canceled
	if got := f.snapshot(); got[len(got)-1] != "run:root" {
		t.Fatal(got)
	}
	close(release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock")
	}
}
func TestRunPanicCleanup(t *testing.T) {
	f := newFixture()
	f.run = func(*testNode, context.Context) error { panic("run panic") }
	defer func() {
		if got := recover(); got != "run panic" {
			t.Errorf("panic %v", got)
		}
		es := f.snapshot()
		if es[len(es)-1] != "close:root" {
			t.Error(es)
		}
	}()
	_ = Run(context.Background(), map[string]any{"main": f.def("root")}, Options{})
}
func TestRunCancellationOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false}, {"cancel", context.Canceled, true}, {"wrapped", fmt.Errorf("root: %w", context.Canceled), true},
		{"joined", errors.Join(context.Canceled, context.Canceled), true}, {"mixed", errors.Join(context.Canceled, errBusiness), false},
		{"close", &build.Error{Stage: build.StageClose, Err: context.Canceled}, false}, {"validate", &build.Error{Stage: build.StageValidate, Err: context.Canceled}, false},
		{"prepare without context provenance", &build.Error{Stage: build.StagePrepare, Err: context.Canceled}, false},
		{"phase close", &phaseError{phase: "close", err: context.Canceled}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := newFixture()
			f.run = func(*testNode, context.Context) error {
				if tc.err != nil {
					cancel()
				}
				return tc.err
			}
			err := Run(ctx, map[string]any{"main": f.def("root")}, Options{})
			op := outerOperation(err)
			got := op != nil && op.CancellationOnly()
			if got != tc.want {
				t.Fatalf("got %v want %v: %v", got, tc.want, err)
			}
		})
	}
}

// A late cancellation must not retroactively turn an earlier business failure
// into a graceful signal exit. Close models the interval after that failure.
func TestRunLateCancellation(t *testing.T) {
	for _, stage := range []string{"run", "prepare"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := newFixture()
			if stage == "run" {
				f.run = func(*testNode, context.Context) error { return context.Canceled }
			} else {
				f.prepare = func(*testNode, context.Context) error { return context.Canceled }
			}
			f.close = func(*testNode, context.Context) error { cancel(); return nil }
			err := Run(ctx, map[string]any{"main": f.def("root")}, Options{})
			if !errors.Is(err, context.Canceled) {
				t.Fatal("lost original failure", err)
			}
			if op := outerOperation(err); op == nil || op.CancellationOnly() {
				t.Fatal("late cancellation hid independent failure", err)
			}
		})
	}
}
func TestRunCancellationTypedNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := newFixture()
	f.run = func(*testNode, context.Context) error { cancel(); var err *build.Error; return err }
	err := Run(ctx, map[string]any{"main": f.def("root")}, Options{})
	op := outerOperation(err)
	if op == nil || op.CancellationOnly() {
		t.Fatal("typed nil accepted as cancellation", err)
	}
}

func TestRunErrorIdentity(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(fmt.Sprint(typed), func(t *testing.T) {
			f := newFixture()
			cause := &os.PathError{Op: "execute", Path: "artifact", Err: errBusiness}
			f.run = func(*testNode, context.Context) error { return cause }
			var def any = f.def("root")
			if typed {
				def = config.PluginUse{Use: f.kind}
			}
			err := Run(context.Background(), map[string]any{"selected-root": def}, Options{RootID: "selected-root"})
			if err == nil || !strings.Contains(err.Error(), `id="selected-root"`) || !strings.Contains(err.Error(), fmt.Sprintf("use=%q", f.kind)) {
				t.Fatalf("missing root identity: %v", err)
			}
			var original *os.PathError
			if !errors.Is(err, errBusiness) || !errors.As(err, &original) || original != cause {
				t.Fatalf("lost original error: %v", err)
			}
		})
	}
}

func TestRunIdentityComesFromBuiltGraph(t *testing.T) {
	f := newFixture()
	graph := map[string]any{"main": f.def("root")}
	f.construct = func(nodeConfig) error { graph["main"] = map[string]any{"use": "changed-input-kind"}; return nil }
	f.run = func(*testNode, context.Context) error { return errBusiness }
	err := Run(context.Background(), graph, Options{})
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("use=%q", f.kind)) || strings.Contains(err.Error(), "changed-input-kind") {
		t.Fatalf("identity followed caller mutation: %v", err)
	}
	if !errors.Is(err, errBusiness) {
		t.Fatal(err)
	}
}

func TestRunExposesOuterOperation(t *testing.T) {
	f := newFixture()
	f.run = func(*testNode, context.Context) error { return errBusiness }
	err := Run(context.Background(), map[string]any{"main": f.def("root")}, Options{})
	var op *build.OperationError
	if !errors.As(err, &op) || op == nil || outerOperation(err) != op {
		t.Fatalf("missing own operation: %v", err)
	}
	var detail *build.Error
	if !errors.As(op.PrimaryError(), &detail) || detail.Stage != build.StageUse || detail.ID != "main" || detail.Use != f.kind || !errors.Is(err, errBusiness) {
		t.Fatal(err)
	}
	if !strings.Contains(err.Error(), "app run") {
		t.Fatal("lost display phase", err)
	}
}
func nestedOperation(cleanup bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := newFixture()
	if cleanup {
		f.close = func(*testNode, context.Context) error { return errCleanup }
	}
	return build.WithRoot[*testNode](ctx, map[string]any{"inner": f.def("inner")}, "inner", func(c context.Context, _ *testNode) error { cancel(); return c.Err() })
}
func TestRunNestedOperationFailure(t *testing.T) {
	for _, name := range []string{"mixed", "cleanup", "active parent", "pure parent", "display wrapper", "legacy close"} {
		t.Run(name, func(t *testing.T) {
			inner := nestedOperation(name == "cleanup")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := newFixture()
			f.run = func(*testNode, context.Context) error {
				if name != "active parent" {
					cancel()
				}
				switch name {
				case "mixed":
					return errors.Join(inner, errBusiness)
				case "display wrapper":
					return &phaseError{phase: "operation", err: inner}
				case "legacy close":
					return &build.Error{Stage: build.StageClose, Err: context.Canceled}
				}
				return inner
			}
			err := Run(ctx, map[string]any{"main": f.def("root")}, Options{})
			op := outerOperation(err)
			want := name == "pure parent" || name == "display wrapper"
			if op == nil || op.CancellationOnly() != want {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
}
func TestRunFilePreCanceledOperation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprint(deadline), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			var expected error = context.Canceled
			if deadline {
				cancel()
				ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				expected = context.DeadlineExceeded
			} else {
				cancel()
			}
			defer cancel()
			err := RunFile(ctx, "missing-pre-canceled.yaml", Options{})
			op := outerOperation(err)
			if !errors.Is(err, expected) || errors.Is(err, os.ErrNotExist) || op == nil || op.CancellationOnly() == deadline {
				t.Fatal(err)
			}
		})
	}
}

func TestRunDisplayPreservesFailureStage(t *testing.T) {
	for _, stage := range []string{"prepare", "construct", "decode"} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture()
			graph := map[string]any{"main": f.def("root")}
			switch stage {
			case "prepare":
				f.prepare = func(*testNode, context.Context) error { return errors.New("refused") }
			case "construct":
				f.construct = func(nodeConfig) error { return errors.New("refused") }
			case "decode":
				graph["main"].(map[string]any)["config"] = map[string]any{"name": 42}
			}
			err := Run(context.Background(), graph, Options{})
			if err == nil || !strings.Contains(err.Error(), "stage="+stage) {
				t.Fatalf("lost %s stage: %v", stage, err)
			}
		})
	}
}
