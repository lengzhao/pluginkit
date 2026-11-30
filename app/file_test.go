package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.arbitrary")
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRunFileFormats(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			f := newFixture()
			f.run = func(n *testNode, _ context.Context) error {
				if n.cfg.Value != 9007199254740993 {
					t.Errorf("lost integer precision: %d", n.cfg.Value)
				}
				return nil
			}
			body := fmt.Sprintf("main:\n  use: %s\n  config:\n    value: 9007199254740993\n", f.kind)
			if format == "json" {
				body = fmt.Sprintf(`{"main":{"use":%q,"config":{"value":9007199254740993}}}`, f.kind)
			}
			if err := RunFile(context.Background(), writeConfig(t, body), Options{}); err != nil {
				t.Fatal(err)
			}
			if len(f.snapshot()) != 4 {
				t.Fatal(f.snapshot())
			}
		})
	}
}
func TestRunFileRejectsInvalidDocuments(t *testing.T) {
	f := newFixture()
	for _, tc := range []struct{ name, body string }{
		{"empty", "  \n"}, {"null", "null"}, {"empty object", "{}"}, {"sequence", "[]"}, {"scalar", "hello"},
		{"duplicate root", fmt.Sprintf("main: {use: %s}\nmain: {use: %s}", f.kind, f.kind)},
		{"nested duplicate", fmt.Sprintf("main: {use: %s, config: {name: a, name: b}}", f.kind)},
		{"non string key", fmt.Sprintf("main: {use: %s, config: {1: value}}", f.kind)},
		{"extra document", fmt.Sprintf("main: {use: %s}\n---\n{}", f.kind)},
		{"empty extra document", fmt.Sprintf("main: {use: %s}\n---\n", f.kind)},
		{"trailing syntax", fmt.Sprintf("main: {use: %s}\n---\n[", f.kind)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := RunFile(context.Background(), writeConfig(t, tc.body), Options{}); err == nil {
				t.Fatal("accepted invalid document")
			}
			if len(f.snapshot()) != 0 {
				t.Fatal("constructed invalid document", f.snapshot())
			}
		})
	}
}
func TestRunFileErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	err := RunFile(context.Background(), missing, Options{})
	var pe *os.PathError
	if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pe) {
		t.Fatalf("lost file error: %v", err)
	}
	var phase *phaseError
	if !errors.As(err, &phase) || phase.phase != "load" {
		t.Fatal(err)
	}
	if err = RunFile(nil, missing, Options{}); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("nil context read file", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = RunFile(ctx, missing, Options{}); !errors.Is(err, context.Canceled) || errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
