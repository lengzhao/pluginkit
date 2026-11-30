package build

import (
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"reflect"
	"testing"
	"time"
	"unsafe"
)

type instanceProbe struct {
	events               *[]string
	ctx                  context.Context
	prepareErr, closeErr error
	onPrepare, onClose   func()
}

func (n *instanceProbe) Prepare(ctx context.Context) error {
	n.ctx = ctx
	*n.events = append(*n.events, "prepare")
	if n.onPrepare != nil {
		n.onPrepare()
	}
	return n.prepareErr
}
func (n *instanceProbe) Close(ctx context.Context) error {
	if ctx.Err() != nil {
		panic("canceled cleanup")
	}
	*n.events = append(*n.events, "close")
	if n.onClose != nil {
		n.onClose()
	}
	return n.closeErr
}
func TestWithInstanceLifecycle(t *testing.T) {
	events := []string{}
	kind := fmt.Sprintf("test/unregistered/%d", scopeIDs.Add(1))
	err := WithInstance(nil, InstanceInfo{ID: "chosen", Use: kind}, func() (*instanceProbe, error) {
		events = append(events, "create")
		return &instanceProbe{events: &events}, nil
	}, func(ctx context.Context, n *instanceProbe) error {
		if n.ctx != ctx {
			t.Fatal("scope mismatch")
		}
		events = append(events, "use")
		return nil
	})
	if err != nil || !reflect.DeepEqual(events, []string{"create", "prepare", "use", "close"}) {
		t.Fatal(events, err)
	}
	if _, ok := pluginkit.Lookup(kind); ok {
		t.Fatal("registered diagnostic kind")
	}
}
func TestWithInstanceArguments(t *testing.T) {
	for _, mode := range []string{"id", "create", "use", "canceled", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			info := InstanceInfo{ID: "one"}
			ctx := context.Background()
			create := func() (int, error) { calls++; return 1, nil }
			use := func(context.Context, int) error { t.Fatal("used invalid call"); return nil }
			stage := StageResolve
			switch mode {
			case "id":
				info.ID = ""
			case "create":
				create = nil
			case "use":
				use = nil
			case "canceled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "deadline":
				c, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
				ctx = c
			}
			op := getScopeOp(t, WithInstance(ctx, info, create, use))
			detail := op.PrimaryError().(*Error)
			if calls != 0 || detail.Stage != stage || op.CancellationOnly() != (mode == "canceled") {
				t.Fatal(calls, op)
			}
		})
	}
}
func TestWithInstanceFailures(t *testing.T) {
	for _, typed := range []bool{false, true} {
		events := []string{}
		op := getScopeOp(t, WithInstance[any](context.Background(), InstanceInfo{ID: "nil"}, func() (any, error) {
			if typed {
				return (*instanceProbe)(nil), nil
			}
			return nil, nil
		}, func(context.Context, any) error { t.Fatal("used nil"); return nil }))
		if op.PrimaryError().(*Error).Stage != StageTypeCheck || len(events) != 0 {
			t.Fatal(op)
		}
	}
	events := []string{}
	node := &instanceProbe{events: &events}
	cause := &Error{Stage: StageClose, ID: "other", Err: outcomeBusiness}
	op := getScopeOp(t, WithInstance(context.Background(), InstanceInfo{ID: "owned", Use: "label"}, func() (*instanceProbe, error) { return node, cause }, func(context.Context, *instanceProbe) error { t.Fatal("used failed factory"); return nil }))
	detail := op.PrimaryError().(*Error)
	if len(events) != 0 || detail.Stage != StageConstruct || detail.ID != "owned" || detail.Use != "label" || !errors.Is(op, cause) {
		t.Fatal(events, op)
	}
}
func TestInstanceAndRootScopeOutcomes(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		stage   Stage
		pure    bool
		cleanup bool
	}{
		{"construct", StageConstruct, false, false}, {"construct-cancel", StageConstruct, false, false},
		{"prepare", StagePrepare, false, true},
		{"prepare-nil-cancel", StageResolve, true, false}, {"create-nil-cancel", StageResolve, true, false}, {"prepare-pure", StagePrepare, true, false}, {"prepare-late", StagePrepare, false, false},
		{"use", StageUse, false, true}, {"use-self", StageUse, false, false}, {"use-pure", StageUse, true, false}, {"use-nil-cancel", StageUse, true, false},
		{"use-mixed", StageUse, false, false}, {"use-late", StageUse, false, false}, {"deadline", StageUse, false, false}, {"typed-nil", StageUse, false, false},
		{"cleanup", "", false, true}, {"panic", "", false, false},
	} {
		for _, path := range []string{"instance", "root"} {
			t.Run(tc.mode+"/"+path, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				events := []string{}
				n := &instanceProbe{events: &events}
				if tc.cleanup {
					n.closeErr = outcomeCleanup
				}
				switch tc.mode {
				case "prepare":
					n.prepareErr = outcomeBusiness
				case "prepare-nil-cancel":
					n.onPrepare = cancel
				case "prepare-pure":
					n.prepareErr = context.Canceled
					n.onPrepare = cancel
				case "prepare-late":
					n.prepareErr = context.Canceled
					n.onClose = cancel
				case "use-late":
					n.onClose = cancel
				}
				create := func() (*instanceProbe, error) {
					events = append(events, "create")
					if tc.mode == "create-nil-cancel" {
						cancel()
					}
					if tc.mode == "construct" {
						return n, outcomeBusiness
					}
					if tc.mode == "construct-cancel" {
						cancel()
						return n, context.Canceled
					}
					return n, nil
				}
				use := func(context.Context, *instanceProbe) error {
					events = append(events, "use")
					switch tc.mode {
					case "use":
						return outcomeBusiness
					case "use-self", "use-late":
						return context.Canceled
					case "use-pure":
						cancel()
						return context.Canceled
					case "use-nil-cancel":
						cancel()
						return nil
					case "use-mixed":
						cancel()
						return errors.Join(context.Canceled, outcomeBusiness)
					case "deadline":
						cancel()
						return context.DeadlineExceeded
					case "typed-nil":
						cancel()
						return (*Error)(nil)
					case "panic":
						panic("instance panic")
					}
					return nil
				}
				kind := fmt.Sprintf("test/instance-outcomes/%d", scopeIDs.Add(1))
				var err error
				var caught any
				func() {
					defer func() { caught = recover() }()
					if path == "root" {
						pluginkit.Register(kind, create)
						err = WithRoot(ctx, map[string]any{"chosen": map[string]any{"use": kind}}, "chosen", use)
					} else {
						err = WithInstance(ctx, InstanceInfo{ID: "chosen", Use: kind}, create, use)
					}
				}()
				if tc.mode == "panic" {
					if caught != "instance panic" || n.ctx.Err() != context.Canceled || events[len(events)-1] != "close" {
						t.Fatal(events, caught)
					}
					return
				}
				if caught != nil {
					t.Fatal(caught)
				}
				op := getScopeOp(t, err)
				if op.CancellationOnly() != tc.pure || len(op.CleanupErrors()) != btoi(tc.cleanup) {
					t.Fatal(op)
				}
				if tc.stage != "" {
					primary := op.PrimaryError()
					detail := primary.(*Error)
					if detail.Stage != tc.stage || detail.ID != "chosen" || detail.Use != kind || !errors.Is(op, primary) {
						t.Fatal(op)
					}
					if tc.mode == "prepare-pure" && detail.ContextError() != context.Canceled {
						t.Fatal(detail.ContextError())
					}
				} else if op.PrimaryError() != nil {
					t.Fatal(op)
				}
				if tc.cleanup {
					if !errors.Is(op, outcomeCleanup) || !errors.Is(op, op.CleanupErrors()[0].Err) {
						t.Fatal(op)
					}
				}
				if tc.mode == "construct" || tc.mode == "construct-cancel" {
					if !reflect.DeepEqual(events, []string{"create"}) {
						t.Fatal(events)
					}
				}
			})
		}
	}
}
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestWithInstanceOpaqueNil(t *testing.T) {
	op := getScopeOp(t, WithInstance(context.Background(), InstanceInfo{ID: "native"}, func() (unsafe.Pointer, error) { return nil, nil }, func(context.Context, unsafe.Pointer) error { t.Error("used nil native handle"); return nil }))
	if op.PrimaryError().(*Error).Stage != StageTypeCheck {
		t.Fatal(op)
	}
	native := unsafe.Pointer(new(int))
	called := false
	err := WithInstance(context.Background(), InstanceInfo{ID: "native"}, func() (unsafe.Pointer, error) { return native, nil }, func(_ context.Context, p unsafe.Pointer) error {
		called = true
		if p != native {
			t.Error("native pointer changed")
		}
		return nil
	})
	if err != nil || !called {
		t.Fatal(err, called)
	}
}
