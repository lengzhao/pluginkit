package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

func TestRunFileJSONUnicode(t *testing.T) {
	f := newFixture()
	f.run = func(n *testNode, _ context.Context) error {
		if n.cfg.Name != "😀" || n.cfg.Value != 9007199254740993 {
			t.Errorf("decoded config: %+v", n.cfg)
		}
		return nil
	}
	body := fmt.Sprintf(`{"main":{"use":%q,"config":{"name":"\ud83d\ude00","value":9007199254740993}}}`, f.kind)
	if err := RunFile(context.Background(), writeConfig(t, body), Options{}); err != nil {
		t.Fatal(err)
	}
}
func TestRunFileJSONDuplicateDecodedKeys(t *testing.T) {
	f := newFixture()
	body := fmt.Sprintf(`{"main":{"use":%q,"config":{"name":"one","na\u006de":"two"}}}`, f.kind)
	if err := RunFile(context.Background(), writeConfig(t, body), Options{}); err == nil {
		t.Fatal("accepted decoded duplicate keys")
	}
	if len(f.snapshot()) != 0 {
		t.Fatal(f.snapshot())
	}
}
func TestRunFileSafeDiagnostics(t *testing.T) {
	f := newFixture()
	body := fmt.Sprintf("main: {use: %s, config: {name: !!int SAMPLE_VALUE}}", f.kind)
	err := RunFile(context.Background(), writeConfig(t, body), Options{})
	if err == nil {
		t.Fatal("accepted invalid explicit tag")
	}
	if strings.Contains(err.Error(), "SAMPLE_VALUE") {
		t.Fatal("configuration value leaked in public diagnostic")
	}
	cause := errors.Unwrap(err)
	if cause == nil || !strings.Contains(cause.Error(), "SAMPLE_VALUE") {
		t.Fatal("underlying diagnostic not preserved")
	}
}

func TestRunFileStringAliasKeys(t *testing.T) {
	f := newFixture()
	f.run = func(n *testNode, _ context.Context) error {
		if n.cfg.Name != "aliased" {
			t.Errorf("alias key not decoded: %+v", n.cfg)
		}
		return nil
	}
	body := fmt.Sprintf("main:\n  use: %s\n  config:\n    &name name: original\nselected:\n  use: %s\n  config:\n    *name: aliased\n", f.kind, f.kind)
	if err := RunFile(context.Background(), writeConfig(t, body), Options{RootID: "selected"}); err != nil {
		t.Fatal(err)
	}
}
func TestRunFileAliasKeyValidation(t *testing.T) {
	for _, tc := range []struct{ name, config string }{
		{"duplicate alias", "    &key name: first\n    *key: second\n"},
		{"duplicate literal", "    &key name: first\n    name: second\n"},
		{"nonstring target", "    name: &key 42\n    *key: ignored\n"},
		{"collection target", "    name: &key [one]\n    *key: ignored\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			body := fmt.Sprintf("main:\n  use: %s\n  config:\n%s", f.kind, tc.config)
			if err := RunFile(context.Background(), writeConfig(t, body), Options{}); err == nil {
				t.Fatal("accepted invalid alias key")
			}
			if len(f.snapshot()) != 0 {
				t.Fatal("constructed invalid configuration", f.snapshot())
			}
		})
	}
}

func TestRunFileSafeLocatedDiagnostics(t *testing.T) {
	f := newFixture()
	for _, tc := range []struct{ name, body, category, location string }{
		{"duplicate", fmt.Sprintf("main:\n  use: %s\n  config:\n    name: SAMPLE_VALUE\n    name: SAMPLE_OTHER\n", f.kind), "duplicate key", "line=5 column=5"},
		{"nonstring", fmt.Sprintf("main:\n  use: %s\n  config:\n    42: SAMPLE_VALUE\n", f.kind), "key must be a string", "line=4 column=5"},
		{"extra", fmt.Sprintf("main: {use: %s}\n---\n{}\n", f.kind), "multiple documents", "line=3 column=1"},
		{"shape", "[]", "expected an object document", "line=1 column=1"},
		{"json located shape", "\n\n  []", "expected an object document", "line=3 column=3"},
		{"yaml located shape", "---\n\n - value\n", "expected an object document", "line=3 column=2"},
		{"syntax", "main: [SAMPLE_VALUE", "invalid YAML syntax", ""},
		{"value", fmt.Sprintf("main: {use: %s, config: {name: !!int SAMPLE_VALUE}}", f.kind), "invalid YAML value", ""},
		{"json duplicate", fmt.Sprintf(`{"main":{"use":%q,"config":{"SAMPLE_KEY":1,"SAMPLE_KEY":2}}}`, f.kind), "duplicate key", "line=1 column="},
		{"empty", "  \n", "empty document", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.body)
			err := RunFile(context.Background(), path, Options{})
			if err == nil {
				t.Fatal("accepted invalid config")
			}
			if tc.name == "empty" && !errors.Is(err, io.EOF) {
				t.Fatal("lost EOF cause", err)
			}
			message := err.Error()
			for _, want := range []string{fmt.Sprintf("file=%q", path), tc.category, tc.location} {
				if !strings.Contains(message, want) {
					t.Fatalf("missing safe detail %q: %s", want, message)
				}
			}
			for _, secret := range []string{"SAMPLE_VALUE", "SAMPLE_OTHER", "SAMPLE_KEY"} {
				if strings.Contains(message, secret) {
					t.Fatalf("configuration data leaked: %s", message)
				}
			}
			var phase *phaseError
			if !errors.As(err, &phase) || errors.Unwrap(err) != phase.err {
				t.Fatal("underlying error chain changed")
			}
		})
	}
}
