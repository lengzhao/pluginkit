package manager

import (
	"context"
	"errors"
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
