package build_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

type aliasBenchConfig struct {
	Version int `json:"version"`
}
type aliasBenchNode struct{ version int }
type aliasBenchDeps struct {
	Children []*aliasBenchNode `json:"children,omitempty"`
}

func (n *aliasBenchNode) Close(context.Context) error { return nil }
func init() {
	pluginkit.Register("benchmark/alias-managed", func(c aliasBenchConfig, _ aliasBenchDeps) (*aliasBenchNode, error) {
		return &aliasBenchNode{version: c.Version}, nil
	})
}
func aliasBenchGraph(n, version, changed int) map[string]any {
	graph := make(map[string]any, n)
	children := make([]string, 0, n-1)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("node-%d", i)
		v := 0
		if i < changed {
			v = version
		}
		graph[id] = map[string]any{"use": "benchmark/alias-managed", "config": map[string]any{"version": v}}
		if i > 0 {
			children = append(children, id)
		}
	}
	if len(children) > 0 {
		graph["node-0"].(map[string]any)["deps"] = map[string]any{"children": children}
	}
	return graph
}
func BenchmarkAliasManagedLifecycle(b *testing.B) {
	for _, n := range []int{1, 4, 8, 64, 256, 1024} {
		for _, mode := range []string{"WithRoot", "Open"} {
			b.Run(fmt.Sprintf("n-%d/%s", n, mode), func(b *testing.B) {
				graph := aliasBenchGraph(n, 0, 0)
				ctx := context.Background()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if mode == "WithRoot" {
						if err := build.WithRoot(ctx, graph, "node-0", func(context.Context, *aliasBenchNode) error { return nil }); err != nil {
							b.Fatal(err)
						}
					} else {
						r, err := build.Open[*aliasBenchNode](ctx, graph, "node-0")
						if err != nil {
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
func BenchmarkAliasRuntimeUpdate(b *testing.B) {
	for _, n := range []int{1, 4, 8, 64, 256, 1024} {
		for _, mode := range []string{"borrowed", "small-dirty", "rebuild"} {
			b.Run(fmt.Sprintf("n-%d/%s", n, mode), func(b *testing.B) {
				changed := 0
				if mode == "small-dirty" {
					changed = 1
				}
				if mode == "rebuild" {
					changed = n
				}
				a, z := aliasBenchGraph(n, 1, changed), aliasBenchGraph(n, 2, changed)
				ctx := context.Background()
				r, err := build.Open[*aliasBenchNode](ctx, a, "node-0")
				if err != nil {
					b.Fatal(err)
				}
				defer r.Close()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					g := z
					if i%2 == 1 {
						g = a
					}
					if _, err := r.Update(ctx, g); err != nil {
						b.Fatal(err)
					}
				}
				b.StopTimer() // Exclude final Close from update time and allocations.
			})
		}
	}
}
