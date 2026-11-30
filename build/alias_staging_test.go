package build

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/lengzhao/pluginkit"
)

type aliasProbe struct {
	name             string
	events           *[]string
	prepared, closed int
	prepare          func() error
}

func (n *aliasProbe) Prepare(context.Context) error {
	n.prepared++
	if n.prepare != nil {
		return n.prepare()
	}
	return nil
}
func (n *aliasProbe) Close(context.Context) error {
	n.closed++
	*n.events = append(*n.events, n.name)
	return nil
}

type aliasProbeConfig struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}
type aliasProbeDeps struct {
	Children []*aliasProbe `json:"children,omitempty"`
}

func aliasFixture(create func(aliasProbeConfig) (*aliasProbe, error)) (string, func(string, int, ...string) map[string]any) {
	kind := fmt.Sprintf("test/alias-stage/%d", managedTestIDs.Add(1))
	pluginkit.Register(kind, func(c aliasProbeConfig, _ aliasProbeDeps) (*aliasProbe, error) { return create(c) })
	return kind, func(name string, version int, children ...string) map[string]any {
		d := map[string]any{"use": kind, "config": map[string]any{"name": name, "version": version}}
		if len(children) > 0 {
			d["deps"] = map[string]any{"children": children}
		}
		return d
	}
}
func TestCandidateAliasOwnership(t *testing.T) {
	var events []string
	first := &aliasProbe{name: "first", events: &events}
	shared := &aliasProbe{name: "shared", events: &events}
	kind, def := aliasFixture(func(c aliasProbeConfig) (*aliasProbe, error) {
		if c.Name == "first" {
			return first, nil
		}
		return shared, nil
	})
	err := WithRoot[*aliasProbe](context.Background(), map[string]any{"root": def("duplicate", 0, "a", "b"), "a": def("first", 0), "b": def("shared", 0)}, "root", func(context.Context, *aliasProbe) error { t.Fatal("called use"); return nil })
	var detail *Error
	if !errors.As(err, &detail) || detail.Stage != StageConstruct || detail.ID != "root" || detail.Use != kind || detail.Err.Error() != `candidate "root" aliases another candidate` {
		t.Fatalf("wrong diagnostic: %v", err)
	}
	if first.closed != 1 || shared.closed != 1 || !reflect.DeepEqual(events, []string{"shared", "first"}) {
		t.Fatalf("duplicate acquired/rollback order: %v", events)
	}
}
func TestRuntimeRejectsRetiringAlias(t *testing.T) {
	for _, target := range []string{"root", "child"} {
		t.Run(target, func(t *testing.T) {
			var events []string
			old := map[string]*aliasProbe{}
			alias := false
			_, def := aliasFixture(func(c aliasProbeConfig) (*aliasProbe, error) {
				if alias && c.Name == "root" {
					return old[target], nil
				}
				n := &aliasProbe{name: fmt.Sprintf("%s-%d", c.Name, c.Version), events: &events}
				if c.Version == 0 {
					old[c.Name] = n
				}
				return n, nil
			})
			graph := func(v int) map[string]any {
				return map[string]any{"root": def("root", v, "child"), "child": def("child", v)}
			}
			r, err := Open[*aliasProbe](context.Background(), graph(0), "root")
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			alias = true
			report, err := r.Update(context.Background(), graph(1))
			if report.Committed || report.Failure == nil || report.Failure.ID != "root" || err == nil || err.Error() != `candidate "root" aliases a live instance` || report.Failure.Err != err {
				t.Fatalf("diagnostic: %+v %v", report, err)
			}
			if old["root"].closed != 0 || old["child"].closed != 0 || !reflect.DeepEqual(events, []string{"child-1"}) {
				t.Fatalf("closed live/retiring: %v", events)
			}
			alias = false
			report, err = r.Update(context.Background(), graph(2))
			if err != nil || !report.Committed {
				t.Fatalf("recovery: %+v %v", report, err)
			}
			if old["root"].closed != 1 || old["child"].closed != 1 {
				t.Fatal("lost original ownership")
			}
		})
	}
}
func TestAliasStagingFailureMatrix(t *testing.T) {
	for _, mode := range []string{"borrowed", "mixed", "construct", "live", "typed-nil", "prepare", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			var events []string
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			child := &aliasProbe{name: "child", events: &events}
			root := &aliasProbe{name: "root", events: &events}
			calls := 0
			kind, def := aliasFixture(func(c aliasProbeConfig) (*aliasProbe, error) {
				calls++
				if c.Name == "child" {
					return child, nil
				}
				switch mode {
				case "construct":
					return child, outcomeBusiness
				case "live":
					return child, nil
				case "typed-nil":
					return nil, nil
				case "prepare":
					root.prepare = func() error { return outcomeBusiness }
				case "cancel":
					root.prepare = func() error { cancel(); return nil }
				}
				return root, nil
			})
			defs, err := parseGraph(map[string]any{"root": def("root", 0, "child"), "child": def("child", 0)})
			if err != nil {
				t.Fatal(err)
			}
			p, err := prepareRootPlan[*aliasProbe]("root", defs)
			if err != nil {
				t.Fatal(err)
			}
			cr := &managedRecord{id: "child", use: kind, value: child}
			rr := &managedRecord{id: "root", use: kind, value: root}
			borrowed := map[string]*managedRecord{"child": cr}
			live := []*managedRecord{cr}
			if mode == "borrowed" {
				borrowed["root"] = rr
				live = append(live, rr)
			}
			stage, failure := stageRoot[*aliasProbe](ctx, p, borrowed, live)
			if mode == "borrowed" || mode == "mixed" {
				if failure != nil {
					t.Fatal(failure.legacyError())
				}
			} else {
				want := StageConstruct
				if mode == "typed-nil" {
					want = StageTypeCheck
				}
				if mode == "prepare" {
					want = StagePrepare
				}
				if mode == "cancel" {
					want = StageResolve
				}
				if failure == nil || failure.meta.stage != want || failure.meta.id != "root" || failure.meta.use != kind {
					t.Fatalf("wrong failure: %+v", failure)
				}
				if mode == "live" && failure.cause.Error() != `candidate "root" aliases a live instance` {
					t.Fatal(failure.cause)
				}
				if mode == "construct" || mode == "prepare" {
					if !errors.Is(failure.legacyError(), outcomeBusiness) {
						t.Fatal("lost cause")
					}
				}
			}
			stage.owned.close()
			if child.closed != 0 || child.prepared != 0 {
				t.Fatal("borrowed object touched")
			}
			if mode == "borrowed" {
				if calls != 0 || root.closed != 0 || root.prepared != 0 {
					t.Fatal("all borrowed invoked user code")
				}
			} else if calls != 1 {
				t.Fatalf("construct calls=%d", calls)
			}
			wantClosed := 0
			if mode == "mixed" || mode == "prepare" || mode == "cancel" {
				wantClosed = 1
			}
			if root.closed != wantClosed {
				t.Fatalf("root close=%d want %d", root.closed, wantClosed)
			}
		})
	}
}

func TestAliasStagingNilInterface(t *testing.T) {
	kind := fmt.Sprintf("test/alias-nil/%d", managedTestIDs.Add(1))
	pluginkit.Register(kind, func() (any, error) { return nil, nil })
	defs, err := parseGraph(map[string]any{"root": map[string]any{"use": kind}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := prepareRootPlan[any]("root", defs)
	if err != nil {
		t.Fatal(err)
	}
	stage, failure := stageRoot[any](context.Background(), p, nil, nil)
	if failure == nil || failure.meta.stage != StageTypeCheck || failure.meta.id != "root" || failure.meta.use != kind || failure.cause.Error() != `candidate "root" is nil` {
		t.Fatalf("nil interface diagnostic: %+v", failure)
	}
	if len(stage.owned.records) != 1 {
		t.Fatal("nil registration sequence changed")
	}
	stage.owned.close()
}
