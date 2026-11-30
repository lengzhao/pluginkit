package build_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync/atomic"
	"testing"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

var preparedIDs atomic.Int64
var decodes, defaults, validates atomic.Int64

type preparedConfig struct {
	Value  int              `json:"value"`
	Map    map[string][]int `json:"map"`
	Ptr    *int             `json:"ptr"`
	Empty  []int            `json:"empty"`
	hidden int
}

func (c *preparedConfig) UnmarshalJSON(raw []byte) error {
	decodes.Add(1)
	type plain preparedConfig
	return json.Unmarshal(raw, (*plain)(c))
}
func (c *preparedConfig) SetDefaults() {
	defaults.Add(1)
	c.hidden = 9
	if c.Map == nil {
		c.Map = map[string][]int{"nested": {1, 2}}
	}
	if c.Ptr == nil {
		x := 7
		c.Ptr = &x
	}
}
func (c *preparedConfig) Validate() error { validates.Add(1); return nil }

type preparedNode struct{ value int }

func TestManagedReusesPreparedConfig(t *testing.T) {
	for _, pointer := range []bool{false, true} {
		t.Run(fmt.Sprint(pointer), func(t *testing.T) {
			kind := fmt.Sprintf("test/prepared/%d", preparedIDs.Add(1))
			newNode := func(c *preparedConfig) (*preparedNode, error) {
				if c.hidden != 9 || *c.Ptr != 7 || c.Map["nested"][0] != 1 || c.Empty == nil {
					t.Fatalf("constructor config changed: %+v", c)
				}
				c.Map["nested"][0] = 99
				*c.Ptr = 99
				c.Empty = append(c.Empty, 9)
				return &preparedNode{value: c.Value}, nil
			}
			if pointer {
				pluginkit.Register(kind, newNode)
			} else {
				pluginkit.Register(kind, func(c preparedConfig) (*preparedNode, error) { return newNode(&c) })
			}
			graph := map[string]any{"main": map[string]any{"use": kind, "config": map[string]any{"empty": []any{}}}}
			decodes.Store(0)
			defaults.Store(0)
			validates.Store(0)
			r, err := build.Open[*preparedNode](context.Background(), graph, "main")
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if decodes.Load() != 1 || defaults.Load() != 1 || validates.Load() != 1 {
				t.Fatalf("Open prepared more than once: decode=%d defaults=%d validate=%d", decodes.Load(), defaults.Load(), validates.Load())
			}
			report, err := r.Update(context.Background(), graph)
			if err != nil || report.Committed {
				t.Fatalf("constructor mutated comparison snapshot: %+v %v", report, err)
			}
			if decodes.Load() != 2 || defaults.Load() != 2 || validates.Load() != 2 {
				t.Fatalf("Update prepared more than once: %d %d %d", decodes.Load(), defaults.Load(), validates.Load())
			}
		})
	}
}

type privateRefConfig struct{ private map[string]int }

func (c *privateRefConfig) SetDefaults() { c.private = map[string]int{"value": 3} }
func TestManagedPreparedConfigPrivateReferenceFallback(t *testing.T) {
	kind := fmt.Sprintf("test/prepared/private/%d", preparedIDs.Add(1))
	pluginkit.Register(kind, func(c privateRefConfig) (*preparedNode, error) {
		if c.private["value"] != 3 {
			t.Fatal("lost private default")
		}
		c.private["value"] = 99
		return &preparedNode{}, nil
	})
	graph := map[string]any{"main": map[string]any{"use": kind}}
	r, err := build.Open[*preparedNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	report, err := r.Update(context.Background(), graph)
	if err != nil || report.Committed {
		t.Fatalf("private snapshot mutated: %+v %v", report, err)
	}
}

func TestRuntimeRootInfo(t *testing.T) {
	a := fmt.Sprintf("test/root-info/%d", preparedIDs.Add(1))
	b := a + "/next"
	pluginkit.Register(a, func() (*preparedNode, error) { return &preparedNode{value: 1}, nil })
	pluginkit.Register(b, func() (*preparedNode, error) { return &preparedNode{value: 2}, nil })
	graph := map[string]any{"chosen": map[string]any{"use": a}}
	r, err := build.Open[*preparedNode](context.Background(), graph, "chosen")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if id, kind := r.RootInfo(); id != "chosen" || kind != a {
		t.Fatalf("root=%q %q", id, kind)
	}
	graph["chosen"] = map[string]any{"use": b}
	if _, err := r.Update(context.Background(), graph); err != nil {
		t.Fatal(err)
	}
	if id, kind := r.RootInfo(); id != "chosen" || kind != b {
		t.Fatalf("stale root=%q %q", id, kind)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if id, kind := r.RootInfo(); id != "chosen" || kind != "" {
		t.Fatalf("closed root=%q %q", id, kind)
	}
}

type cyclicConfig struct {
	Data map[string]any `json:"data"`
}

func (c *cyclicConfig) SetDefaults() {
	c.Data = map[string]any{"value": 1}
	c.Data["left"] = c.Data
	c.Data["right"] = c.Data
}
func TestManagedPreparedConfigCycleFallback(t *testing.T) {
	kind := fmt.Sprintf("test/prepared/cyclic/%d", preparedIDs.Add(1))
	pluginkit.Register(kind, func(c cyclicConfig) (*preparedNode, error) { c.Data["value"] = 99; return &preparedNode{}, nil })
	graph := map[string]any{"main": map[string]any{"use": kind}}
	r, err := build.Open[*preparedNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	report, err := r.Update(context.Background(), graph)
	if err != nil || report.Committed {
		t.Fatalf("cyclic config snapshot changed: %+v %v", report, err)
	}
}

type namedPreparedPointer *int
type dynamicPreparedConfig struct{ Value any }

func (c *dynamicPreparedConfig) UnmarshalJSON(raw []byte) error {
	var input struct {
		Named bool `json:"named"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	value := 7
	if input.Named {
		c.Value = namedPreparedPointer(&value)
	} else {
		c.Value = &value
	}
	return nil
}

type dynamicPreparedNode struct{ value any }

func TestManagedSnapshotPreservesNamedPointerType(t *testing.T) {
	kind := fmt.Sprintf("test/prepared/named/%d", preparedIDs.Add(1))
	pluginkit.Register(kind, func(c dynamicPreparedConfig) (*dynamicPreparedNode, error) {
		return &dynamicPreparedNode{value: c.Value}, nil
	})
	graph := map[string]any{"main": map[string]any{"use": kind, "config": map[string]any{"named": true}}}
	r, err := build.Open[*dynamicPreparedNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	graph["main"].(map[string]any)["config"] = map[string]any{"named": false}
	report, err := r.Update(context.Background(), graph)
	if err != nil || !report.Committed {
		t.Fatalf("dynamic config type change hidden: %+v %v", report, err)
	}
	if err := r.Use(context.Background(), func(n *dynamicPreparedNode) error {
		if _, ok := n.value.(*int); !ok {
			t.Fatalf("stale config type %T", n.value)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

var stableNaN = math.NaN()
var stableComplexNaN = complex(math.NaN(), 1)
var stableHiddenNaN = struct{ hidden [1]float64 }{hidden: [1]float64{math.NaN()}}
var stableNaNSlice = []float64{math.NaN()}
var stableNaNMap = map[string]float64{"value": math.NaN()}

type nanPreparedConfig struct {
	Kind  string `json:"kind"`
	Value any    `json:"-"`
}

func (c *nanPreparedConfig) SetDefaults() {
	switch c.Kind {
	case "float":
		c.Value = &stableNaN
	case "complex":
		c.Value = &stableComplexNaN
	case "hidden":
		c.Value = &stableHiddenNaN
	case "slice":
		c.Value = stableNaNSlice
	case "map":
		c.Value = stableNaNMap
	}
}
func TestManagedSnapshotPreservesNaNIdentityComparison(t *testing.T) {
	kind := fmt.Sprintf("test/prepared/nan/%d", preparedIDs.Add(1))
	pluginkit.Register(kind, func(c nanPreparedConfig) (*dynamicPreparedNode, error) {
		return &dynamicPreparedNode{value: c.Value}, nil
	})
	for _, name := range []string{"float", "complex", "hidden", "slice", "map"} {
		t.Run(name, func(t *testing.T) {
			graph := map[string]any{"main": map[string]any{"use": kind, "config": map[string]any{"kind": name}}}
			r, err := build.Open[*dynamicPreparedNode](context.Background(), graph, "main")
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			report, err := r.Update(context.Background(), graph)
			if err != nil || report.Committed {
				t.Fatalf("unchanged NaN reference rebuilt: %+v %v", report, err)
			}
		})
	}
}
