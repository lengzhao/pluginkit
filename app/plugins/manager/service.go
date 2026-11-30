package manager

import (
	"context"
	"errors"
	"fmt"
	editor "github.com/lengzhao/pluginkit/manager"
	"net"
	"net/http"
	"sync"
	"time"
)

type serviceConfig struct {
	Addr        string `json:"addr"`
	InitialYAML []byte `json:"initialYAML"`
	RootID      string `json:"rootID"`
	Origin      string `json:"origin"`
}
type httpService interface {
	Serve(net.Listener) error
	Shutdown(context.Context) error
	Close() error
}
type service struct {
	addr          string
	http          httpService
	listener      net.Listener
	done          chan struct{}
	serveErr      error
	serveReported bool
	closeOnce     sync.Once
	closeErr      error
}

func newService(cfg serviceConfig) (*service, error) {
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	var handler http.Handler
	var err error
	if cfg.RootID != "" || len(cfg.InitialYAML) != 0 {
		if cfg.RootID == "" {
			cfg.RootID = "main"
		}
		var doc editor.Document
		doc, err = editor.FromYAMLWithRoot(cfg.InitialYAML, cfg.RootID)
		if err != nil {
			return nil, &documentError{cause: err, origin: cfg.Origin}
		}
		handler, err = editor.NewWithDocument(editor.Options{}, doc)
		if err != nil {
			return nil, &documentError{cause: err, origin: cfg.Origin}
		}
	} else {
		handler, err = editor.New(editor.Options{})
	}
	if err != nil {
		return nil, err
	}
	return &service{addr: cfg.Addr, http: &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}}, nil
}
func (s *service) Prepare(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.listener = l
	s.done = make(chan struct{})
	go func() {
		err := s.http.Serve(l)
		if !errors.Is(err, http.ErrServerClosed) {
			s.serveErr = err
		}
		close(s.done)
	}()
	return nil
}
func (s *service) Run(ctx context.Context) error {
	select {
	case <-s.done:
		s.serveReported = s.serveErr != nil
		return s.serveErr
	case <-ctx.Done():
		select {
		case <-s.done:
			if s.serveErr != nil {
				s.serveReported = s.serveErr != nil
				return s.serveErr
			}
		default:
		}
		return ctx.Err()
	}
}
func (s *service) Close(context.Context) error {
	s.closeOnce.Do(func() {
		if s.listener == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.closeErr = s.http.Shutdown(ctx)
		if s.closeErr != nil {
			s.closeErr = errors.Join(s.closeErr, s.http.Close())
		}
		<-s.done
		if !s.serveReported {
			s.closeErr = errors.Join(s.closeErr, s.serveErr)
		}
	})
	return s.closeErr
}

// Keep parser values out of final process diagnostics; the original cause remains inspectable.
type documentError struct {
	cause  error
	origin string
}

func (e *documentError) Error() string {
	message := "invalid document structure"
	var detail *editor.ImportError
	if errors.As(e.cause, &detail) {
		message = detail.Error()
	}
	if e.origin != "" {
		return fmt.Sprintf("manager initial document: origin=%q: %s", e.origin, message)
	}
	return "manager initial document: " + message
}
func (e *documentError) Unwrap() error { return e.cause }
