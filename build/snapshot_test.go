package build

import (
	"context"
	"fmt"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/lengzhao/pluginkit"
)

var snapshotIDs atomic.Int64

type retainedConfig struct {
	Value int    `json:"value"`
	Work  []byte `json:"-"`
}
type retainedNode struct{ value int }
type retainedDeps struct {
	Child *retainedNode `json:"child,omitempty"`
}

func TestManagedPlanReleasesConstructorArguments(t *testing.T) {
	kind := fmt.Sprintf("test/retained-config/%d", snapshotIDs.Add(1))
	pluginkit.Register(kind, func(c *retainedConfig, _ retainedDeps) (*retainedNode, error) {
		c.Work = make([]byte, 1<<20)
		return &retainedNode{value: c.Value}, nil
	})
	graph := map[string]any{"main": map[string]any{"use": kind, "deps": map[string]any{"child": "child"}}, "child": map[string]any{"use": kind}}
	r, err := Open[*retainedNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	check := func() {
		for _, n := range r.current.plan.steps {
			if n.preparedConfig.IsValid() {
				t.Errorf("plan still owns constructor argument for %s", n.use.ID)
			}
		}
	}
	check()
	graph["main"].(map[string]any)["config"] = map[string]any{"value": 1}
	if _, err := r.Update(context.Background(), graph); err != nil {
		t.Fatal(err)
	}
	check() // Includes the prepared argument of the reused, unconstructed child.
}
func TestSnapshotBoundsCyclicContainerAllocation(t *testing.T) {
	data := make([]any, 65536)
	data[0] = data
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, ok := snapshotConfig(reflect.ValueOf(data))
	runtime.ReadMemStats(&after)
	if ok {
		t.Fatal("expected bounded fallback for cyclic container")
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 4<<20 {
		t.Fatalf("copy allocated %d bytes before falling back", allocated)
	}
}
