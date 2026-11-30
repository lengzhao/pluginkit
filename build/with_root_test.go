package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lengzhao/pluginkit"
)

var scopeIDs atomic.Int64

type scopeConfig struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}
type scopeDeps struct {
	Children []*scopeNode `json:"children,omitempty"`
}
type scopeNode struct {
	cfg scopeConfig
	f   *scopeFixture
	ctx context.Context
}
type scopeFixture struct {
	kind    string
	events  []string
	prepare func(*scopeNode, context.Context) error
	close   func(*scopeNode, context.Context) error
	nodes   []*scopeNode
}

func newScopeFixture() *scopeFixture {
	f := &scopeFixture{kind: fmt.Sprintf("test/scope/%d", scopeIDs.Add(1))}
	pluginkit.Register(f.kind, func(c scopeConfig, _ scopeDeps) (any, error) {
		f.events = append(f.events, "new:"+c.Name)
		if c.Mode == "construct" {
			return nil, outcomeBusiness
		}
		if c.Mode == "wrong" {
			return &ownerProbe{name: "wrong", events: &f.events}, nil
		}
		n := &scopeNode{cfg: c, f: f}
		f.nodes = append(f.nodes, n)
		return n, nil
	})
	return f
}
func (f *scopeFixture) def(name, mode string) map[string]any {
	return map[string]any{"use": f.kind, "config": map[string]any{"name": name, "mode": mode}}
}
func (n *scopeNode) Prepare(ctx context.Context) error {
	n.ctx = ctx
	n.f.events = append(n.f.events, "prepare:"+n.cfg.Name)
	if n.f.prepare != nil {
		return n.f.prepare(n, ctx)
	}
	if n.cfg.Mode == "prepare" {
		return outcomeBusiness
	}
	return nil
}
func (n *scopeNode) Close(ctx context.Context) error {
	n.f.events = append(n.f.events, "close:"+n.cfg.Name)
	if n.f.close != nil {
		return n.f.close(n, ctx)
	}
	if n.cfg.Mode == "close" {
		return outcomeCleanup
	}
	return nil
}
func getScopeOp(t *testing.T, err error) *OperationError {
	t.Helper()
	var op *OperationError
	if err == nil || !errors.As(err, &op) || op == nil {
		t.Fatalf("expected outer operation: %v", err)
	}
	return op
}
func TestWithRootLifecycle(t *testing.T) {
	f := newScopeFixture()
	root := f.def("root", "")
	root["deps"] = map[string]any{"children": []any{"shared", "shared"}}
	calls := 0
	err := WithRoot[*scopeNode](context.Background(), map[string]any{"selected": root, "shared": f.def("dep", "")}, "selected", func(ctx context.Context, n *scopeNode) error {
		calls++
		f.events = append(f.events, "use:"+n.cfg.Name)
		return outcomeBusiness
	})
	op := getScopeOp(t, err)
	var detail *Error
	if calls != 1 || !errors.Is(err, outcomeBusiness) || !errors.As(op.PrimaryError(), &detail) || detail.Stage != StageUse || detail.ID != "selected" || detail.Use != f.kind {
		t.Fatalf("invalid primary: %v", err)
	}
	if !reflect.DeepEqual(f.events, []string{"new:dep", "prepare:dep", "new:root", "prepare:root", "use:root", "close:root", "close:dep"}) {
		t.Fatal(f.events)
	}
}
func TestWithRootArguments(t *testing.T) {
	for _, name := range []string{"nil callback", "empty root", "no main guessing", "canceled", "preflight", "unreachable invalid", "unserializable"} {
		t.Run(name, func(t *testing.T) {
			f := newScopeFixture()
			g := map[string]any{"main": f.def("root", "")}
			root := "main"
			ctx := context.Background()
			use := func(context.Context, *scopeNode) error { t.Fatal("unexpected callback"); return nil }
			switch name {
			case "nil callback":
				use = nil
			case "empty root":
				root = ""
			case "no main guessing":
				root = "missing"
			case "canceled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "preflight":
				g["main"].(map[string]any)["config"] = map[string]any{"unknown": true}
			case "unreachable invalid":
				g["unused"] = nil
			case "unserializable":
				g["unused"] = map[string]any{"use": f.kind, "config": map[string]any{"value": func() {}}}
			}
			op := getScopeOp(t, WithRoot(ctx, g, root, use))
			if len(f.events) != 0 {
				t.Fatal(f.events)
			}
			if op.CancellationOnly() != (name == "canceled") {
				t.Fatal(op)
			}
		})
	}
	f := newScopeFixture()
	if err := WithRoot[*scopeNode](nil, map[string]any{"main": f.def("root", "")}, "main", func(ctx context.Context, _ *scopeNode) error {
		if ctx == nil {
			t.Fatal("nil callback ctx")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestWithRootContextOrder(t *testing.T) {
	for _, initialFailure := range []bool{false, true} {
		t.Run(fmt.Sprint(initialFailure), func(t *testing.T) {
			f := newScopeFixture()
			mode := ""
			if initialFailure {
				mode = "prepare"
			}
			var prep context.Context
			f.prepare = func(_ *scopeNode, ctx context.Context) error {
				prep = ctx
				if initialFailure {
					return outcomeBusiness
				}
				return nil
			}
			f.close = func(_ *scopeNode, ctx context.Context) error {
				if (prep.Err() != nil) != (!initialFailure) {
					t.Errorf("cancel order initialFailure=%v context=%v", initialFailure, prep.Err())
				}
				d, ok := ctx.Deadline()
				if ctx.Err() != nil || !ok || time.Until(d) < 4*time.Second {
					t.Error("cleanup context")
				}
				return nil
			}
			err := WithRoot[*scopeNode](context.Background(), map[string]any{"main": f.def("root", mode)}, "main", func(context.Context, *scopeNode) error { return nil })
			if (err != nil) != initialFailure {
				t.Fatal(err)
			}
			if prep.Err() != context.Canceled {
				t.Fatal("scope context escaped active")
			}
		})
	}
}
func TestWithRootCancellationBeforeCallback(t *testing.T) {
	f := newScopeFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.prepare = func(*scopeNode, context.Context) error { cancel(); return nil }
	calls := 0
	op := getScopeOp(t, WithRoot[*scopeNode](ctx, map[string]any{"main": f.def("root", "")}, "main", func(context.Context, *scopeNode) error { calls++; return nil }))
	if calls != 0 || !op.CancellationOnly() || f.events[len(f.events)-1] != "close:root" {
		t.Fatal(calls, op, f.events)
	}
}
func TestWithRootOutcomeMatrix(t *testing.T) {
	for _, name := range []string{"construct", "prepare", "wrong", "use", "close", "cancel nil", "cancel", "active cancel", "deadline", "mixed business", "mixed cleanup", "typed nil"} {
		t.Run(name, func(t *testing.T) {
			f := newScopeFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			mode := ""
			switch name {
			case "construct", "prepare", "wrong", "close":
				mode = name
			case "mixed cleanup":
				mode = "close"
			}
			err := WithRoot[*scopeNode](ctx, map[string]any{"main": f.def("root", mode)}, "main", func(context.Context, *scopeNode) error {
				switch name {
				case "use":
					return outcomeBusiness
				case "cancel nil":
					cancel()
					return nil
				case "cancel", "mixed cleanup":
					cancel()
					return context.Canceled
				case "active cancel":
					return context.Canceled
				case "deadline":
					return context.DeadlineExceeded
				case "mixed business":
					cancel()
					return errors.Join(context.Canceled, outcomeBusiness)
				case "typed nil":
					cancel()
					var e *Error
					return e
				}
				return nil
			})
			op := getScopeOp(t, err)
			if op.CancellationOnly() != (name == "cancel" || name == "cancel nil") {
				t.Fatalf("classification %s: %v", name, op)
			}
			if name == "close" && op.PrimaryError() != nil {
				t.Fatal("cleanup became primary")
			}
			if name == "mixed cleanup" && (!errors.Is(err, outcomeCleanup) || !errors.Is(err, context.Canceled)) {
				t.Fatal("lost mixed failures")
			}
		})
	}
}
func TestWithRootLateCancellation(t *testing.T) {
	for _, mode := range []string{"use", "prepare"} {
		t.Run(mode, func(t *testing.T) {
			f := newScopeFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "prepare" {
				f.prepare = func(*scopeNode, context.Context) error { return context.Canceled }
			}
			f.close = func(*scopeNode, context.Context) error { cancel(); return nil }
			op := getScopeOp(t, WithRoot[*scopeNode](ctx, map[string]any{"main": f.def("root", "")}, "main", func(context.Context, *scopeNode) error { return context.Canceled }))
			if op.CancellationOnly() {
				t.Fatal("late signal hid failure")
			}
		})
	}
}
func TestWithRootPanicCleanup(t *testing.T) {
	f := newScopeFixture()
	defer func() {
		if recover() != "scope panic" {
			t.Error("lost panic")
		}
		if f.events[len(f.events)-1] != "close:root" || f.nodes[0].ctx.Err() != context.Canceled {
			t.Error(f.events)
		}
	}()
	_ = WithRoot[*scopeNode](context.Background(), map[string]any{"main": f.def("root", "")}, "main", func(context.Context, *scopeNode) error { panic("scope panic") })
}

type nilScopeReporter struct{ value bool }

func (e *nilScopeReporter) Error() string          { return "typed nil reporter" }
func (e *nilScopeReporter) CancellationOnly() bool { return e.value }

type nilTrueScopeReporter struct{}

func (e *nilTrueScopeReporter) Error() string          { return "typed nil true reporter" }
func (e *nilTrueScopeReporter) CancellationOnly() bool { return true }

type nilScopeUnwrapper struct{ cause error }

func (e *nilScopeUnwrapper) Error() string { return "typed nil unwrap" }
func (e *nilScopeUnwrapper) Unwrap() error { return e.cause }

type nilScopeMultiUnwrapper struct{ causes []error }

func (e *nilScopeMultiUnwrapper) Error() string   { return "typed nil multi unwrap" }
func (e *nilScopeMultiUnwrapper) Unwrap() []error { return e.causes }
func TestWithRootTypedNilCauseDoesNotClassifyOrPanic(t *testing.T) {
	var reporter *nilScopeReporter
	var trueReporter *nilTrueScopeReporter
	var single *nilScopeUnwrapper
	var multi *nilScopeMultiUnwrapper
	for _, cause := range []error{reporter, trueReporter, single, multi} {
		t.Run(fmt.Sprintf("%T", cause), func(t *testing.T) {
			f := newScopeFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			op := getScopeOp(t, WithRoot[*scopeNode](ctx, map[string]any{"main": f.def("root", "")}, "main", func(context.Context, *scopeNode) error { cancel(); return cause }))
			if op.CancellationOnly() {
				t.Fatal("typed nil treated as cooperative cancellation")
			}
		})
	}
}
func TestWithRootTypedNilFormatting(t *testing.T) {
	for _, prepare := range []bool{false, true} {
		t.Run(fmt.Sprint(prepare), func(t *testing.T) {
			f := newScopeFixture()
			var cause *os.PathError
			if prepare {
				f.prepare = func(*scopeNode, context.Context) error { return cause }
			}
			err := WithRoot[*scopeNode](context.Background(), map[string]any{"main": f.def("root", "")}, "main", func(context.Context, *scopeNode) error { return cause })
			op := getScopeOp(t, err)
			if op.Error() == "" || op.PrimaryError().Error() == "" {
				t.Fatal("empty diagnostic")
			}
			var original *os.PathError
			if !errors.As(err, &original) || original != nil || !errors.Is(err, cause) {
				t.Fatal("original nil error lost")
			}
		})
	}
}
func TestWithRootPrimaryIsInReturnedChain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	op := getScopeOp(t, WithRoot[any](ctx, nil, "main", func(context.Context, any) error { return nil }))
	if !errors.Is(op, op.PrimaryError()) {
		t.Fatal("primary view not in operation chain")
	}
}
func TestWithRootPreflightNamesFailingNode(t *testing.T) {
	kind := fmt.Sprintf("test/no-config/%d", scopeIDs.Add(1))
	pluginkit.Register(kind, func() (*scopeNode, error) { t.Fatal("constructed invalid graph"); return nil, nil })
	f := newScopeFixture()
	root := f.def("root", "")
	root["deps"] = map[string]any{"children": []any{"dep"}}
	graph := map[string]any{"main": root, "dep": map[string]any{"use": kind, "config": map[string]any{"unexpected": true}}}
	op := getScopeOp(t, WithRoot[*scopeNode](context.Background(), graph, "main", func(context.Context, *scopeNode) error { t.Fatal("unexpected callback"); return nil }))
	var detail *Error
	if !errors.As(op.PrimaryError(), &detail) || detail.Stage != StageDecode || detail.ID != "dep" || detail.Use != kind {
		t.Fatalf("wrong node metadata: %v", op)
	}
	_, legacy := Open[*scopeNode](context.Background(), graph, "main")
	var legacyDetail *Error
	if legacy == nil || errors.As(legacy, &legacyDetail) || legacy.Error() != `instance "dep" does not take config` {
		t.Fatalf("legacy failure changed: %v", legacy)
	}
}
