package manager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFromYAMLWithRoot(t *testing.T) {
	raw := []byte("main: {use: missing, config: {n: 9007199254740993}}\nother: {use: missing}")
	doc, err := FromYAMLWithRoot(raw, "main")
	if err != nil || doc.RootID != "main" || len(doc.Shared) != 1 || doc.Plugin.Config["n"] != 9007199254740993 {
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
