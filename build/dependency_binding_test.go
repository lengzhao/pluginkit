package build

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/lengzhao/pluginkit"
)

type bindingFace interface{ Marker() int }
type bindingValue struct{ value int }

func (v *bindingValue) Marker() int { return v.value }

var bindingDecodeCalls atomic.Int64
var bindingDecodeFail atomic.Bool
var bindingDecodeError = errors.New("dependency decode failed")

type bindingDeps struct {
	First    bindingFace   `json:"first"`
	Items    []bindingFace `json:"items,omitempty"`
	Optional *bindingValue `json:"optional,omitempty"`
	hidden   int
}

func (d *bindingDeps) UnmarshalJSON(raw []byte) error {
	bindingDecodeCalls.Add(1)
	if string(raw) != "{}" {
		return errors.New("deps decoded with nonempty config")
	}
	if bindingDecodeFail.Load() {
		return bindingDecodeError
	}
	d.Items = []bindingFace{&bindingValue{88}}
	d.Optional = &bindingValue{99}
	d.hidden = 42
	return nil
}

type bindingRoot struct{ deps bindingDeps }
type bindingConfig struct {
	Value int `json:"value"`
}

func bindingGraph(t *testing.T, items any, includeItems, badValue bool) (map[string]any, *atomic.Int64) {
	t.Helper()
	suffix := managedTestIDs.Add(1)
	leaf, root := fmt.Sprintf("test/binding/leaf/%d", suffix), fmt.Sprintf("test/binding/root/%d", suffix)
	calls := &atomic.Int64{}
	pluginkit.Register(leaf, func(c bindingConfig) (any, error) {
		if badValue {
			return "wrong dynamic type", nil
		}
		return &bindingValue{c.Value}, nil
	})
	pluginkit.Register(root, func(_ struct{}, d bindingDeps) (*bindingRoot, error) { calls.Add(1); return &bindingRoot{d}, nil })
	deps := map[string]any{"first": "a"}
	if includeItems {
		deps["items"] = items
	}
	graph := map[string]any{"root": map[string]any{"use": root, "deps": deps}, "a": map[string]any{"use": leaf, "config": map[string]any{"value": 1}}, "b": map[string]any{"use": leaf, "config": map[string]any{"value": 2}}}
	return graph, calls
}
func TestManagedDependencyDecodeAndBindings(t *testing.T) {
	for _, mode := range []string{"ordered-duplicates", "missing", "empty"} {
		t.Run(mode, func(t *testing.T) {
			bindingDecodeCalls.Store(0)
			bindingDecodeFail.Store(false)
			items := any([]any{"b", "a", "b"})
			if mode == "empty" {
				items = []any{}
			}
			graph, calls := bindingGraph(t, items, mode != "missing", false)
			err := WithRoot[*bindingRoot](context.Background(), graph, "root", func(_ context.Context, r *bindingRoot) error {
				if r.deps.First.Marker() != 1 || r.deps.Optional.Marker() != 99 || r.deps.hidden != 42 {
					t.Fatal("lost decode initial state or scalar binding")
				}
				var markers []int
				for _, v := range r.deps.Items {
					markers = append(markers, v.Marker())
				}
				want := []int{2, 1, 2}
				if mode == "missing" {
					want = []int{88}
				}
				if mode == "empty" {
					want = nil
					if r.deps.Items == nil {
						t.Fatal("explicit empty list became nil")
					}
				}
				if !reflect.DeepEqual(markers, want) {
					t.Fatalf("got %v want %v", markers, want)
				}
				return nil
			})
			if err != nil || bindingDecodeCalls.Load() != 1 || calls.Load() != 1 {
				t.Fatalf("decode/construct calls %d/%d: %v", bindingDecodeCalls.Load(), calls.Load(), err)
			}
		})
	}
}
func TestManagedDependencyPreflightAndDecodeFailures(t *testing.T) {
	for _, mode := range []string{"missing-required", "decode-before-bind", "dynamic-type"} {
		t.Run(mode, func(t *testing.T) {
			bindingDecodeCalls.Store(0)
			bindingDecodeFail.Store(mode == "decode-before-bind")
			defer bindingDecodeFail.Store(false)
			graph, calls := bindingGraph(t, nil, false, true)
			if mode == "missing-required" {
				delete(graph["root"].(map[string]any)["deps"].(map[string]any), "first")
			}
			err := WithRoot[*bindingRoot](context.Background(), graph, "root", func(context.Context, *bindingRoot) error { t.Fatal("unexpected use"); return nil })
			var detail *Error
			if !errors.As(err, &detail) || detail.ID != "root" || detail.Stage != StageDeps || calls.Load() != 0 {
				t.Fatalf("lost failure boundary: %v", err)
			}
			want := int64(1)
			if mode == "missing-required" {
				want = 0
			}
			if bindingDecodeCalls.Load() != want {
				t.Fatalf("decode calls=%d want %d", bindingDecodeCalls.Load(), want)
			}
			if mode == "decode-before-bind" && !errors.Is(err, bindingDecodeError) {
				t.Fatal("binding hid decode failure")
			}
		})
	}
}
func TestManagedBorrowedDependenciesDoNotDecodeAgain(t *testing.T) {
	bindingDecodeCalls.Store(0)
	bindingDecodeFail.Store(false)
	graph, calls := bindingGraph(t, []any{"b", "a", "b"}, true, false)
	r, err := Open[*bindingRoot](context.Background(), graph, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	report, err := r.Update(context.Background(), graph)
	if err != nil || report.Committed || bindingDecodeCalls.Load() != 1 || calls.Load() != 1 {
		t.Fatalf("borrowed decoded/constructed again: %+v %v", report, err)
	}
	graph["a"].(map[string]any)["config"] = map[string]any{"value": 3}
	report, err = r.Update(context.Background(), graph)
	if err != nil || !report.Committed || bindingDecodeCalls.Load() != 2 || calls.Load() != 2 {
		t.Fatalf("dependent not rebuilt: %+v %v", report, err)
	}
	if err := r.Use(context.Background(), func(root *bindingRoot) error {
		if root.deps.First.Marker() != 3 || root.deps.Items[1].Marker() != 3 {
			t.Fatal("stale dependency binding")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeDependencyOrderAndRepresentation(t *testing.T) {
	bindingDecodeCalls.Store(0)
	bindingDecodeFail.Store(false)
	graph, calls := bindingGraph(t, []any{"b", "a", "b"}, true, false)
	r, err := Open[*bindingRoot](context.Background(), graph, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	deps := graph["root"].(map[string]any)["deps"].(map[string]any)
	deps["items"] = []string{"a", "b", "b"}
	report, err := r.Update(context.Background(), graph)
	if err != nil || !report.Committed || calls.Load() != 2 {
		t.Fatalf("order change not rebuilt: %+v %v", report, err)
	}
	if err := r.Use(context.Background(), func(root *bindingRoot) error {
		if root.deps.Items[0].Marker() != 1 || root.deps.Items[1].Marker() != 2 || root.deps.Items[2].Marker() != 2 {
			t.Fatal("lost changed order/duplicates")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	deps["items"] = []any{"a", "b", "b"}
	report, err = r.Update(context.Background(), graph)
	if err != nil || report.Committed || calls.Load() != 2 || bindingDecodeCalls.Load() != 2 {
		t.Fatalf("equivalent wire representation rebuilt: %+v %v", report, err)
	}
}

func TestUnmanagedDependencyDecoderStillRunsAtConstruction(t *testing.T) {
	bindingDecodeCalls.Store(0)
	bindingDecodeFail.Store(false)
	graph, calls := bindingGraph(t, []any{"b", "a", "b"}, true, false)
	root, result, err := Build[*bindingRoot](context.Background(), graph, "root")
	if err != nil || root.deps.Optional.Marker() != 99 || len(result.Instances) != 3 || calls.Load() != 1 || bindingDecodeCalls.Load() != 1 {
		t.Fatalf("legacy injection changed: %v", err)
	}
}
