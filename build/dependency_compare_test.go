package build

import (
	"encoding/json"
	"testing"
)

func TestSameDependencies(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b map[string]any
		want bool
	}{
		{"nil", nil, nil, true}, {"empty", map[string]any{}, map[string]any{}, true}, {"nil-empty", nil, map[string]any{}, false},
		{"string", map[string]any{"x": "a"}, map[string]any{"x": "a"}, true},
		{"key", map[string]any{"x": "a"}, map[string]any{"y": "a"}, false},
		{"different", map[string]any{"x": "a"}, map[string]any{"x": "b"}, false},
		{"representations", map[string]any{"x": []string{"a", "a", "b"}}, map[string]any{"x": []any{"a", "a", "b"}}, true},
		{"order", map[string]any{"x": []string{"a", "b"}}, map[string]any{"x": []any{"b", "a"}}, false},
		{"duplicates", map[string]any{"x": []string{"a", "a"}}, map[string]any{"x": []string{"a"}}, false},
		{"scalar-list", map[string]any{"x": "a"}, map[string]any{"x": []any{"a"}}, false},
		{"null-list", map[string]any{"x": nil}, map[string]any{"x": []string(nil)}, true},
		{"nil-list-representation", map[string]any{"x": []any(nil)}, map[string]any{"x": []string(nil)}, true},
		{"empty-list", map[string]any{"x": []string{}}, map[string]any{"x": []any{}}, true},
		{"null-empty", map[string]any{"x": nil}, map[string]any{"x": []any{}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameDependencies(tc.a, tc.b); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
func TestSameDependenciesMatchesWireComparison(t *testing.T) {
	pool := []any{nil, "a", "b", []string(nil), []any(nil), []string{}, []any{}, []string{"a"}, []any{"a"}, []string{"a", "b"}, []any{"b", "a"}, []any{"a", "a"}}
	for _, a := range pool {
		for _, b := range pool {
			x, y := map[string]any{"dep": a}, map[string]any{"dep": b}
			xb, _ := json.Marshal(x)
			yb, _ := json.Marshal(y)
			if sameDependencies(x, y) != (string(xb) == string(yb)) {
				t.Fatalf("wire mismatch %T(%v) %T(%v)", a, a, b, b)
			}
		}
	}
}
