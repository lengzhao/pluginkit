package manager

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
	editor "github.com/lengzhao/pluginkit/manager"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

type source struct {
	calls  int
	data   string
	origin string
	err    error
}

func (s *source) Load(context.Context, string) (configio.Document, error) {
	s.calls++
	return configio.Document{Data: []byte(s.data), Origin: s.origin}, s.err
}
func TestManagerCommandInputs(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		data  string
		err   error
		calls int
		bad   bool
	}{
		{args: []string{"--help"}}, {args: []string{"--config", ""}, bad: true}, {args: []string{"--root", ""}, bad: true}, {args: []string{"extra"}, bad: true},
		{args: []string{"--config", "x"}, err: errors.New("missing file"), calls: 1, bad: true},
		{args: []string{"--config", "x"}, data: "other: {use: missing}", calls: 1, bad: true},
		{args: []string{"--config", "x"}, data: "", calls: 1, bad: true},
	} {
		s := &source{data: tc.data, err: tc.err}
		c, err := New(Config{Addr: "127.0.0.1:0"}, Deps{Source: s})
		if err != nil {
			t.Fatal(err)
		}
		err = c.Execute(context.Background(), launch.Invocation{Args: tc.args, Out: &bytes.Buffer{}})
		if (err != nil) != tc.bad || s.calls != tc.calls {
			t.Fatalf("args=%v err=%v calls=%d", tc.args, err, s.calls)
		}
	}
}

func TestManagerCommandServesWithoutRunningBusiness(t *testing.T) {
	constructed := 0
	kind := fmt.Sprintf("test/manager-edit-only/%d", testKindID.Add(1))
	pluginkit.Register(kind, func() (int, error) { constructed++; return 1, nil })
	body := "selected: {use: " + kind + "}\nother: {use: missing}"
	encoded := []byte{0xff, 0xfe}
	for _, r := range utf16.Encode([]rune(body)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, r)
	}
	for _, tc := range []struct {
		args []string
		data string
	}{
		{nil, body}, {[]string{"--config", "x", "--root", "selected"}, body}, {[]string{"--config", "x", "--root", "selected"}, string(encoded)},
	} {
		args := tc.args
		reservation, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := reservation.Addr().String()
		reservation.Close()
		s := &source{data: tc.data}
		c, _ := New(Config{Addr: addr}, Deps{Source: s})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- c.Execute(ctx, launch.Invocation{Args: args}) }()
		client := http.Client{Timeout: time.Second}
		deadline := time.Now().Add(3 * time.Second)
		var body []byte
		for time.Now().Before(deadline) {
			resp, err := client.Get("http://" + addr + "/api/bootstrap")
			if err == nil {
				body, _ = io.ReadAll(resp.Body)
				resp.Body.Close()
				break
			}
			time.Sleep(time.Millisecond * 10)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("command hung")
		}
		if len(body) == 0 {
			t.Fatal("server did not start")
		}
		wantCalls := 0
		if args != nil {
			wantCalls = 1
			var response struct {
				Document struct {
					RootID string `json:"rootId"`
				} `json:"document"`
			}
			if err := json.Unmarshal(body, &response); err != nil || response.Document.RootID != "selected" {
				t.Fatal(string(body), err)
			}
		}
		if s.calls != wantCalls || constructed != 0 {
			t.Fatal("edit read/run mismatch", s.calls, constructed)
		}
	}
}

func TestManagerCommandParseDiagnosticSafe(t *testing.T) {
	s := &source{data: "main: {use: missing, config: {n: !!int SENSITIVE_VALUE}}"}
	c, _ := New(Config{}, Deps{Source: s})
	err := c.Execute(context.Background(), launch.Invocation{Args: []string{"--config", "input"}})
	if err == nil || strings.Contains(err.Error(), "SENSITIVE_VALUE") {
		t.Fatalf("unsafe public parse diagnostic: %v", err)
	}
}

func TestSourceUsageErrorIsLoadFailure(t *testing.T) {
	cause := &launch.UsageError{Reason: "internal source parsing"}
	c, _ := New(Config{}, Deps{Source: &source{err: cause}})
	err := c.Execute(context.Background(), launch.Invocation{Args: []string{"--config", "x"}})
	if _, direct := err.(*launch.UsageError); direct || !errors.Is(err, cause) {
		t.Fatalf("unqualified source failure: %v", err)
	}
}

func TestManagerDocumentDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, data, category, message string }{
		{"syntax", "main: [", "yaml", "invalid YAML"},
		{"typed value", "main: {use: missing, config: {n: !!int SENSITIVE_VALUE}}", "yaml", "invalid YAML"},
		{"root", "other: {use: missing}", "root", "selected root"},
		{"structure", "main: {use: missing, config: scalar}", "structure", "document structure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origin := "memory://profiles/team.yaml"
			s := &source{data: tc.data, origin: origin}
			c, _ := New(Config{}, Deps{Source: s})
			err := c.Execute(context.Background(), launch.Invocation{Args: []string{"--config", "request-path"}})
			var detail *editor.ImportError
			if !errors.As(err, &detail) || detail.Category != tc.category || !strings.Contains(err.Error(), origin) || !strings.Contains(err.Error(), tc.message) || strings.Contains(err.Error(), "SENSITIVE_VALUE") {
				t.Fatalf("diagnostic: %v", err)
			}
			if tc.name == "typed value" {
				cause := errors.Unwrap(detail)
				if cause == nil || !errors.Is(err, cause) || !strings.Contains(cause.Error(), "SENSITIVE_VALUE") {
					t.Fatal("original cause lost", err)
				}
			}
		})
	}
}

var testKindID atomic.Uint64
