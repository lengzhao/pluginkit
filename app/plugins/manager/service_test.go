package manager

import (
	"bytes"
	"context"
	"errors"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServiceLifecycle(t *testing.T) {
	s, err := newService(serviceConfig{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if s.listener != nil {
		t.Fatal("New listened")
	}
	if err = s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	addr := s.listener.Addr().String()
	resp, err := http.Get("http://" + addr + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = s.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	case <-time.After(time.Second):
		t.Fatal("worker leaked")
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal("port held", err)
	}
	defer l.Close()
	conflict, _ := newService(serviceConfig{Addr: addr})
	if err = conflict.Prepare(context.Background()); err == nil {
		t.Fatal("occupied port accepted")
	}
	if err = conflict.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type failingHTTP struct {
	stop chan struct{}
	boom error
}

func (f *failingHTTP) Serve(l net.Listener) error {
	defer l.Close()
	<-f.stop
	return http.ErrServerClosed
}
func (f *failingHTTP) Shutdown(context.Context) error { return f.boom }
func (f *failingHTTP) Close() error                   { close(f.stop); return nil }
func TestShutdownFailure(t *testing.T) {
	s, _ := newService(serviceConfig{Addr: "127.0.0.1:0"})
	boom := errors.New("shutdown failed")
	s.http = &failingHTTP{stop: make(chan struct{}), boom: boom}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(context.Background()); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	default:
		t.Fatal("did not wait for worker")
	}
}

type lateFailureHTTP struct {
	stop chan struct{}
	boom error
}

func (f *lateFailureHTTP) Serve(l net.Listener) error     { defer l.Close(); <-f.stop; return f.boom }
func (f *lateFailureHTTP) Shutdown(context.Context) error { close(f.stop); return nil }
func (f *lateFailureHTTP) Close() error                   { return nil }
func TestCloseReportsLateServeFailure(t *testing.T) {
	s, _ := newService(serviceConfig{Addr: "127.0.0.1:0"})
	boom := errors.New("late worker failure")
	s.http = &lateFailureHTTP{stop: make(chan struct{}), boom: boom}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Close(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("worker failure lost: %v", err)
	}
}

type ownerContextHTTP struct {
	got                       context.Context
	stop                      chan struct{}
	shutdownCalls, closeCalls int
	closeErr                  error
}

func (f *ownerContextHTTP) Serve(l net.Listener) error {
	defer l.Close()
	<-f.stop
	return http.ErrServerClosed
}
func (f *ownerContextHTTP) Shutdown(ctx context.Context) error {
	f.got = ctx
	f.shutdownCalls++
	if err := ctx.Err(); err != nil {
		return err
	}
	close(f.stop)
	return nil
}
func (f *ownerContextHTTP) Close() error { f.closeCalls++; close(f.stop); return f.closeErr }
func TestCloseUsesOwnerContext(t *testing.T) {
	for _, mode := range []string{"active", "canceled", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			type key struct{}
			ctx := context.WithValue(context.Background(), key{}, "cleanup owner")
			deadline := time.Now().Add(time.Minute)
			if mode == "deadline" {
				deadline = time.Now().Add(-time.Second)
			}
			ctx, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()
			if mode == "canceled" {
				cancel()
			}
			forced := errors.New("forced close error")
			h := &ownerContextHTTP{stop: make(chan struct{}), closeErr: forced}
			s, _ := newService(serviceConfig{Addr: "127.0.0.1:0"})
			s.http = h
			if err := s.Prepare(context.Background()); err != nil {
				t.Fatal(err)
			}
			err := s.Close(ctx)
			if h.got != ctx || h.got.Value(key{}) != "cleanup owner" {
				t.Fatalf("cleanup context was replaced: %v", h.got)
			}
			if mode == "active" {
				if err != nil || h.closeCalls != 0 {
					t.Fatal(err, h.closeCalls)
				}
			} else {
				if !errors.Is(err, ctx.Err()) || !errors.Is(err, forced) || h.closeCalls != 1 {
					t.Fatal(err, h.closeCalls)
				}
			}
			select {
			case <-s.done:
			default:
				t.Fatal("returned before worker exit")
			}
			if again := s.Close(context.Background()); again != err || h.shutdownCalls != 1 {
				t.Fatal("cleanup not idempotent", again, h.shutdownCalls)
			}
		})
	}
}

func TestManagerServiceKindCompatibility(t *testing.T) {
	if _, ok := pluginkit.Lookup(ServiceKind); !ok {
		t.Fatal("service kind removed")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("duplicate registration accepted")
			}
		}()
		pluginkit.Register(ServiceKind, newService)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var addr string
	graph := map[string]any{"manager": map[string]any{"use": ServiceKind, "config": map[string]any{"addr": "127.0.0.1:0", "initialYAML": []byte("main: {use: missing, config: {n: 9007199254740993}}"), "rootID": "main"}}}
	err := build.WithRoot[*service](ctx, graph, "manager", func(scope context.Context, s *service) error {
		addr = s.listener.Addr().String()
		client := http.Client{Timeout: time.Second}
		resp, err := client.Get("http://" + addr + "/api/bootstrap")
		if err != nil {
			return err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode != 200 || !bytes.Contains(data, []byte("9007199254740993")) {
			t.Fatal(resp.StatusCode, string(data))
		}
		cancel()
		return s.Run(scope)
	})
	var op *build.OperationError
	if !errors.As(err, &op) || !op.CancellationOnly() {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal("port retained", err)
	}
	defer l.Close()
	graph["manager"].(map[string]any)["config"] = map[string]any{"addr": addr}
	err = build.WithRoot[*service](context.Background(), graph, "manager", func(context.Context, *service) error { t.Fatal("used failed listener"); return nil })
	var detail *build.Error
	if !errors.As(err, &detail) || detail.Stage != build.StagePrepare || detail.ID != "manager" || detail.Use != ServiceKind {
		t.Fatal(err)
	}
}
