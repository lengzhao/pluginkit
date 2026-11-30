package launch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

var mainIDs atomic.Int64

type mainPorts struct {
	bytes.Buffer
	closed bool
}

func (p *mainPorts) Close() error { p.closed = true; return nil }

type mainProbe struct {
	call   Invocation
	events *[]string
}

func (p *mainProbe) Prepare(context.Context) error {
	*p.events = append(*p.events, "prepare")
	if p.call.Out != nil {
		return errors.New("invocation bound before prepare")
	}
	return nil
}
func (p *mainProbe) SetInvocation(call Invocation) {
	*p.events = append(*p.events, "bind")
	p.call = call
}
func (p *mainProbe) Run(ctx context.Context) error {
	*p.events = append(*p.events, "run")
	data, err := io.ReadAll(p.call.In)
	if err != nil {
		return err
	}
	fmt.Fprintf(p.call.Out, "%s:%s", p.call.Args[0], data)
	p.call.Args[0] = "modified"
	return nil
}
func (p *mainProbe) Close(context.Context) error { *p.events = append(*p.events, "close"); return nil }
func TestRunMainBuildsConfiguredRootAndBorrowsInvocation(t *testing.T) {
	var events []string
	kind := fmt.Sprintf("test/launch-main/%d", mainIDs.Add(1))
	pluginkit.Register(kind, func() (*mainProbe, error) { return &mainProbe{events: &events}, nil })
	input, out, stderr := &mainPorts{}, &mainPorts{}, &mainPorts{}
	input.WriteString("payload")
	args := []string{"original"}
	graph := map[string]any{"main": map[string]any{"use": kind}}
	if err := RunMain(context.Background(), graph, "", Invocation{Args: args, In: input, Out: out, Err: stderr}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "original:payload" || args[0] != "original" || input.closed || out.closed || stderr.closed || !reflect.DeepEqual(events, []string{"prepare", "bind", "run", "close"}) {
		t.Fatalf("events=%v output=%q", events, out.String())
	}
}

type plainMain struct{ run func(context.Context) error }

func (p *plainMain) Run(ctx context.Context) error { return p.run(ctx) }
func TestRunMainSupportsPlainRunnableAndPreservesUseFailure(t *testing.T) {
	boom := errors.New("business failed")
	kind := fmt.Sprintf("test/plain-main/%d", mainIDs.Add(1))
	pluginkit.Register(kind, func() (*plainMain, error) { return &plainMain{run: func(context.Context) error { return boom }}, nil })
	err := RunMain(context.Background(), map[string]any{"selected": map[string]any{"use": kind}}, "selected", Invocation{})
	var op *build.OperationError
	var detail *build.Error
	if !errors.As(err, &op) || !errors.As(op.PrimaryError(), &detail) || detail.ID != "selected" || detail.Stage != build.StageUse || !errors.Is(err, boom) {
		t.Fatalf("lost operation: %v", err)
	}
}
func TestRunMainConcurrentInvocationsAreIndependent(t *testing.T) {
	kind := fmt.Sprintf("test/concurrent-main/%d", mainIDs.Add(1))
	pluginkit.Register(kind, func() (*mainProbe, error) { events := []string{}; return &mainProbe{events: &events}, nil })
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out bytes.Buffer
			args := []string{fmt.Sprint(i)}
			err := RunMain(context.Background(), map[string]any{"main": map[string]any{"use": kind}}, "main", Invocation{Args: args, Out: &out})
			if err != nil || out.String() != fmt.Sprintf("%d:", i) || args[0] != fmt.Sprint(i) {
				t.Errorf("crossed invocation %d: %q %v", i, out.String(), err)
			}
		}(i)
	}
	wg.Wait()
}

func TestRunMainCancellationBoundaries(t *testing.T) {
	for _, mode := range []string{"before", "parent", "local-child"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			kind := fmt.Sprintf("test/cancel-main/%d", mainIDs.Add(1))
			pluginkit.Register(kind, func() (*plainMain, error) {
				calls++
				return &plainMain{run: func(scope context.Context) error {
					if mode == "parent" {
						cancel()
					} else {
						child, stop := context.WithCancel(scope)
						stop()
						if child.Err() != context.Canceled || scope.Err() != nil {
							t.Fatal("child cancellation reached parent")
						}
					}
					return nil
				}}, nil
			})
			if mode == "before" {
				cancel()
			}
			err := RunMain(ctx, map[string]any{"main": map[string]any{"use": kind}}, "main", Invocation{})
			if mode == "local-child" {
				if err != nil || calls != 1 {
					t.Fatal(err, calls)
				}
			} else {
				var op *build.OperationError
				if !errors.As(err, &op) || !op.CancellationOnly() || !errors.Is(err, context.Canceled) {
					t.Fatal("lost frozen cancellation", err)
				}
				want := 1
				if mode == "before" {
					want = 0
				}
				if calls != want {
					t.Fatal("constructed canceled root", calls)
				}
			}
		})
	}
}
