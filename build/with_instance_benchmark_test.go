package build_test

import (
	"context"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
	"testing"
)

type instanceBenchConfig struct {
	Count int    `json:"count"`
	Data  []byte `json:"data"`
}
type instanceBenchNode struct{ value int }

func (n *instanceBenchNode) Prepare(context.Context) error { return nil }
func (n *instanceBenchNode) Close(context.Context) error   { return nil }
func newInstanceBench(c instanceBenchConfig) (*instanceBenchNode, error) {
	return &instanceBenchNode{value: c.Count + len(c.Data)}, nil
}
func init() { pluginkit.Register("benchmark/instance-lifecycle", newInstanceBench) }
func BenchmarkInstanceRootLifecycle(b *testing.B) {
	for _, size := range []int{0, 65536} {
		for _, mode := range []string{"root", "instance"} {
			b.Run(fmt.Sprintf("bytes-%d/%s", size, mode), func(b *testing.B) {
				cfg := instanceBenchConfig{Count: 7, Data: make([]byte, size)}
				graph := map[string]any{"root": map[string]any{"use": "benchmark/instance-lifecycle", "config": map[string]any{"count": 7, "data": cfg.Data}}}
				ctx := context.Background()
				use := func(_ context.Context, n *instanceBenchNode) error {
					if n.value != 7+size {
						panic("wrong benchmark value")
					}
					return nil
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					var err error
					if mode == "root" {
						err = build.WithRoot(ctx, graph, "root", use)
					} else {
						err = build.WithInstance(ctx, build.InstanceInfo{ID: "root", Use: "benchmark/instance-lifecycle"}, func() (*instanceBenchNode, error) { return newInstanceBench(cfg) }, use)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
