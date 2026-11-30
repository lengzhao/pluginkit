package build

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/lengzhao/pluginkit"
)

var managedTestIDs atomic.Int64

type managedTestConfig struct {
	Bad     bool `json:"bad"`
	Version int  `json:"version"`
}
type managedTestDeps struct {
	Child *managedTestNode `json:"child,omitempty"`
}
type managedTestNode struct {
	bad    bool
	ctx    context.Context
	closed int
}

func (n *managedTestNode) Prepare(ctx context.Context) error {
	n.ctx = ctx
	if n.bad {
		return outcomeBusiness
	}
	return nil
}
func (n *managedTestNode) Close(context.Context) error { n.closed++; return nil }
func managedKind() string {
	kind := fmt.Sprintf("test/managed-core/%d", managedTestIDs.Add(1))
	pluginkit.Register(kind, func(c managedTestConfig, _ managedTestDeps) (*managedTestNode, error) {
		return &managedTestNode{bad: c.Bad}, nil
	})
	return kind
}
func TestManagedSharedStageBorrowing(t *testing.T) {
	kind := managedKind()
	defs, err := parseGraph(map[string]any{"main": map[string]any{"use": kind, "config": map[string]any{"bad": true}, "deps": map[string]any{"child": "child"}}, "child": map[string]any{"use": kind}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := prepareRootPlan[*managedTestNode]("main", defs)
	if err != nil {
		t.Fatal(err)
	}
	borrowed := &managedTestNode{}
	record := &managedRecord{id: "child", use: kind, value: borrowed}
	ctx := context.Background()
	stage, failure := stageRoot[*managedTestNode](ctx, p, map[string]*managedRecord{"child": record}, []*managedRecord{record})
	if failure == nil || !errors.Is(failure.legacyError(), outcomeBusiness) || failure.meta.id != "main" {
		t.Fatal("lost stage failure")
	}
	stage.owned.close()
	if borrowed.closed != 0 {
		t.Fatal("closed borrowed dependency")
	}
	if n := stage.records["main"].value.(*managedTestNode); n.closed != 1 || n.ctx.Err() != nil {
		t.Fatal("invalid rollback context or ownership")
	}
	for _, n := range p.steps {
		if n.preparedConfig.IsValid() {
			t.Fatal("retained staging arg")
		}
	}
}
func TestRuntimePublicationKeepsPreparationContext(t *testing.T) {
	kind := managedKind()
	graph := map[string]any{"main": map[string]any{"use": kind}}
	r, err := Open[*managedTestNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Use(context.Background(), func(n *managedTestNode) error {
		if n.ctx.Err() != nil {
			t.Fatal("Open canceled prep context")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	graph["main"].(map[string]any)["config"] = map[string]any{"version": 1}
	if _, err := r.Update(context.Background(), graph); err != nil {
		t.Fatal(err)
	}
	r.Use(context.Background(), func(n *managedTestNode) error {
		if n.ctx.Err() != nil {
			t.Fatal("publication canceled prep context")
		}
		return nil
	})
}
func TestRuntimeLegacyOutcomeCompatibility(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open[any](ctx, nil, "main"); err != context.Canceled {
		t.Fatal("changed direct cancellation", err)
	}
	kind := managedKind()
	graph := map[string]any{"main": map[string]any{"use": kind}}
	r, err := Open[*managedTestNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	graph["main"].(map[string]any)["config"] = map[string]any{"bad": true}
	report, err := r.Update(context.Background(), graph)
	var detail *Error
	if err == nil || !errors.As(err, &detail) || detail.Stage != StagePrepare || report.Failure == nil || report.Failure.ID != "main" || report.Committed {
		t.Fatalf("changed report: %+v %v", report, err)
	}
	r.Close()
	if _, err := r.Update(context.Background(), graph); err != ErrClosed {
		t.Fatal(err)
	}
}

func TestRuntimeReportedFailureRemainsInErrorChain(t *testing.T) {
	kind := managedKind()
	graph := map[string]any{"main": map[string]any{"use": kind}}
	r, err := Open[*managedTestNode](context.Background(), graph, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	graph["main"].(map[string]any)["config"] = map[string]any{"bad": true}
	report, err := r.Update(context.Background(), graph)
	if report.Failure == nil || !errors.Is(err, report.Failure.Err) {
		t.Fatalf("reported primary detached from returned chain: %+v %v", report, err)
	}
}
