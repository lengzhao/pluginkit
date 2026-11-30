package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFromYAMLWithRoot(t *testing.T) {
	raw := []byte("main: {use: missing, config: {n: 9007199254740993}}\nother: {use: missing}")
	doc, err := FromYAMLWithRoot(raw, "main")
	if err != nil || doc.RootID != "main" || len(doc.Shared) != 1 || fmt.Sprint(doc.Plugin.Config["n"]) != "9007199254740993" {
		t.Fatalf("%+v %v", doc, err)
	}
	for _, root := range []string{"", "absent"} {
		if _, err := FromYAMLWithRoot(raw, root); err == nil {
			t.Fatal(root)
		}
	}
	for _, raw := range []string{"main: []", "main: {use: missing, config: scalar}", "main: {use: missing, deps: scalar}", "main: {use: missing, deps: {child: {config: {}}}}"} {
		if _, err := FromYAMLWithRoot([]byte(raw), "main"); err == nil {
			t.Fatal(raw)
		}
	}
}
func TestNewWithDocument(t *testing.T) {
	doc := Document{RootID: "main", Plugin: PluginNode{Use: "unregistered/initial", Config: map[string]any{"n": json.Number("9007199254740993"), "nested": map[string]any{"items": []any{"original"}}}}}
	handler, err := NewWithDocument(Options{}, doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewWithDocument(Options{InitialYAML: "main: {}"}, doc); err == nil {
		t.Fatal("ambiguous initial input")
	}
	doc.Plugin.Config["nested"].(map[string]any)["items"].([]any)[0] = "changed"
	for range 2 {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "9007199254740993") || !strings.Contains(rec.Body.String(), "original") || strings.Contains(rec.Body.String(), "changed") || !strings.Contains(rec.Body.String(), "unknown_kind") {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	if _, err := NewWithDocument(Options{}, Document{}); err == nil {
		t.Fatal("accepted invalid document")
	}
}

func TestNewWithDocumentRejectsMalformedDependency(t *testing.T) {
	doc := Document{RootID: "main", Plugin: PluginNode{Use: "missing", Deps: map[string]any{"bad": 17}}}
	if _, err := NewWithDocument(Options{}, doc); err == nil {
		t.Fatal("malformed dependency silently removed")
	}
}

func TestInitialDocumentRejectsMutableCustomValues(t *testing.T) {
	doc := Document{RootID: "main", Plugin: PluginNode{Use: "missing", Config: map[string]any{"n": big.NewInt(9007199254740993)}}}
	if _, err := NewWithDocument(Options{}, doc); err == nil {
		t.Fatal("accepted custom mutable value without a reliable snapshot")
	}
}
func TestInitialDocumentParserValueSnapshot(t *testing.T) {
	doc := Document{RootID: "main", Plugin: PluginNode{Use: "missing", Config: map[string]any{"time": time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), "items": []any{int64(9007199254740993)}}}}
	handler, err := NewWithDocument(Options{}, doc)
	if err != nil {
		t.Fatal(err)
	}
	doc.Plugin.Config["items"].([]any)[0] = int64(7)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "9007199254740993") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestImportErrorCategories(t *testing.T) {
	for _, tc := range []struct{ data, root, category string }{
		{"main: [", "main", "yaml"},
		{"main: {use: missing}", "absent", "root"},
		{"main: {use: missing}", "", "root"},
		{"main: {config: {}}", "main", "structure"},
	} {
		_, err := FromYAMLWithRoot([]byte(tc.data), tc.root)
		var detail *ImportError
		if !errors.As(err, &detail) || detail.Category != tc.category || errors.Unwrap(detail) == nil {
			t.Fatalf("category=%s err=%v", tc.category, err)
		}
	}
}
