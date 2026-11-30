package build_test

import (
	"context"
	"testing"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

type benchPreparedConfig struct {
	Name   string           `json:"name"`
	Count  int              `json:"count"`
	Items  []string         `json:"items"`
	Labels map[string][]int `json:"labels"`
}
type benchPreparedNode struct{ cfg benchPreparedConfig }

func init() {
	pluginkit.Register("benchmark/prepared-config", func(c benchPreparedConfig) (*benchPreparedNode, error) { return &benchPreparedNode{cfg: c}, nil })
}
func BenchmarkManagedConfigPreparation(b *testing.B) {
	for _, tc := range []struct {
		name   string
		config map[string]any
	}{
		{"flat", map[string]any{"name": "demo", "count": 10}},
		{"nested", map[string]any{"name": "demo", "count": 10, "items": []any{"one", "two", "three"}, "labels": map[string]any{"left": []any{1, 2, 3}, "right": []any{4, 5, 6}}}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			graph := map[string]any{"main": map[string]any{"use": "benchmark/prepared-config", "config": tc.config}}
			ctx := context.Background()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				r, err := build.Open[*benchPreparedNode](ctx, graph, "main")
				if err != nil {
					b.Fatal(err)
				}
				if err := r.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
