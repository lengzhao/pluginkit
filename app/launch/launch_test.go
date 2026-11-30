package launch

import (
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
	"io"
	"reflect"
	"sync/atomic"
	"testing"
)

type testLauncher struct {
	events   *[]string
	execute  func(context.Context, Invocation) error
	closeErr error
}

func (l *testLauncher) Prepare(context.Context) error {
	*l.events = append(*l.events, "prepare")
	return nil
}
func (l *testLauncher) Close(context.Context) error {
	*l.events = append(*l.events, "close")
	return l.closeErr
}
func (l *testLauncher) Execute(ctx context.Context, c Invocation) error {
	*l.events = append(*l.events, "execute")
	return l.execute(ctx, c)
}
func TestExecuteScope(t *testing.T) {
	events := []string{}
	boom := errors.New("close failed")
	kind := registerTestLauncher(t, func() (*testLauncher, error) {
		return &testLauncher{events: &events, closeErr: boom, execute: func(_ context.Context, c Invocation) error {
			c.Args[0] = "changed"
			if b, _ := io.ReadAll(c.In); len(b) != 0 {
				t.Fatal(string(b))
			}
			_, _ = c.Out.Write([]byte("ignored"))
			return nil
		}}, nil
	})
	args := []string{"original"}
	err := Execute(context.Background(), map[string]any{"bootstrap": map[string]any{"use": kind}}, Invocation{Args: args})
	var op *build.OperationError
	if !errors.As(err, &op) || !errors.Is(err, boom) || !reflect.DeepEqual(events, []string{"prepare", "execute", "close"}) || args[0] != "original" {
		t.Fatalf("%v %v %v", err, events, args)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = Execute(ctx, nil, Invocation{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if Execute(nil, nil, Invocation{}) == nil {
		t.Fatal("nil context accepted")
	}
	if Execute(context.Background(), map[string]any{"main": map[string]any{"use": kind}}, Invocation{}) == nil {
		t.Fatal("guessed root")
	}
}
func TestUsageErrorDoesNotExposeArguments(t *testing.T) {
	err := &UsageError{Flag: "config", Reason: "requires a value"}
	if err.Error() != "config: requires a value" {
		t.Fatal(err)
	}
}

type borrowedStream struct{ closed bool }

func (s *borrowedStream) Read([]byte) (int, error)    { return 0, io.EOF }
func (s *borrowedStream) Write(b []byte) (int, error) { return len(b), nil }
func (s *borrowedStream) Close() error                { s.closed = true; return nil }
func TestInvocationBorrowedResources(t *testing.T) {
	stream := &borrowedStream{}
	events := []string{}
	kind := registerTestLauncher(t, func() (*testLauncher, error) {
		return &testLauncher{events: &events, execute: func(_ context.Context, c Invocation) error {
			_, _ = io.ReadAll(c.In)
			_, _ = c.Out.Write([]byte("x"))
			_, _ = c.Err.Write([]byte("x"))
			return nil
		}}, nil
	})
	if err := Execute(context.Background(), map[string]any{"bootstrap": map[string]any{"use": kind}}, Invocation{In: stream, Out: stream, Err: stream}); err != nil || stream.closed {
		t.Fatalf("%v closed=%v", err, stream.closed)
	}
}

func TestExecuteRejectsWrongRootAndTypedNil(t *testing.T) {
	wrongKind := registerTestLauncher(t, func() (int, error) { return 1, nil })
	nilKind := registerTestLauncher(t, func() (*testLauncher, error) { return nil, nil })
	for _, kind := range []string{wrongKind, nilKind} {
		if err := Execute(context.Background(), map[string]any{"bootstrap": map[string]any{"use": kind}}, Invocation{}); err == nil {
			t.Fatal("invalid root accepted", kind)
		}
	}
}

var testKindID atomic.Uint64

func registerTestLauncher(t *testing.T, constructor any) string {
	t.Helper()
	kind := fmt.Sprintf("test/launch/%s/%d", t.Name(), testKindID.Add(1))
	pluginkit.Register(kind, constructor)
	return kind
}
