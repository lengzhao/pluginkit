package build_test

import (
	"context"
	"math"
	"testing"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

type scopedBenchNode struct{ value int }
type scopedBenchDeps struct {
	Children []*scopedBenchNode `json:"children,omitempty"`
}
type scopedSpecialConfig struct {
	hidden map[string]int
	NaN    *float64
}

var scopedBenchNaN = math.NaN()

func (c *scopedSpecialConfig) SetDefaults() {
	c.hidden = map[string]int{"value": 1}
	c.NaN = &scopedBenchNaN
}
func init() {
	pluginkit.Register("benchmark/scoped", func(c benchPreparedConfig, _ scopedBenchDeps) (*scopedBenchNode, error) {
		return &scopedBenchNode{value: c.Count}, nil
	})
	pluginkit.Register("benchmark/scoped-special", func(c scopedSpecialConfig) (*scopedBenchNode, error) {
		return &scopedBenchNode{value: c.hidden["value"]}, nil
	})
}
func BenchmarkScopedRootLifecycle(b *testing.B) {
	def := func() map[string]any {
		return map[string]any{"use": "benchmark/scoped", "config": map[string]any{"count": 1}}
	}
	nested := def()
	nested["deps"] = map[string]any{"children": []any{def(), def()}}
	for _, tc := range []struct {
		name string
		root map[string]any
	}{{"flat", def()}, {"nested", nested}, {"private-nan", map[string]any{"use": "benchmark/scoped-special"}}} {
		for _, mode := range []string{"scoped", "runtime"} {
			b.Run(tc.name+"/"+mode, func(b *testing.B) {
				graph := map[string]any{"main": tc.root}
				ctx := context.Background()
				use := func(context.Context, *scopedBenchNode) error { return nil }
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if mode == "scoped" {
						if err := build.WithRoot(ctx, graph, "main", use); err != nil {
							b.Fatal(err)
						}
					} else {
						r, err := build.Open[*scopedBenchNode](ctx, graph, "main")
						if err != nil {
							b.Fatal(err)
						}
						if err := r.Use(ctx, func(n *scopedBenchNode) error { return use(ctx, n) }); err != nil {
							b.Fatal(err)
						}
						if err := r.Close(); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		}
	}
}
