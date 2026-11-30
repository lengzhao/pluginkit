package build_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

type rebuildConfig struct {
	Value       int64             `json:"value"`
	Values      []string          `json:"values,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Fail        bool              `json:"fail"`
	PrepareFail bool              `json:"prepareFail"`
	CloseFail   bool              `json:"closeFail"`
}

func (c *rebuildConfig) SetDefaults() {
	if c.Value == 0 {
		c.Value = 10
	}
}

type rebuildNode struct {
	cfg      rebuildConfig
	child    *rebuildNode
	other    *rebuildNode
	closed   atomic.Int32
	prepared atomic.Int32
}
type rebuildDeps struct {
	Child *rebuildNode `json:"child,omitempty"`
	Other *rebuildNode `json:"other,omitempty"`
}

func (n *rebuildNode) Prepare(context.Context) error {
	n.prepared.Add(1)
	if n.cfg.PrepareFail {
		return errors.New("prepare failed")
	}
	return nil
}
func (n *rebuildNode) Close(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	n.closed.Add(1)
	if n.cfg.CloseFail {
		return errors.New("cleanup failed")
	}
	return nil
}
func init() {
	pluginkit.Register("test/rebuild", func(c rebuildConfig, d rebuildDeps) (*rebuildNode, error) {
		if c.Fail {
			return nil, errors.New("construct failed")
		}
		return &rebuildNode{cfg: c, child: d.Child, other: d.Other}, nil
	})
}
func definition(value int64) map[string]any {
	return map[string]any{"use": "test/rebuild", "config": map[string]any{"value": value}}
}
func graph(a, b, c int64) map[string]any {
	g := map[string]any{"root": definition(a), "child": definition(b), "other": definition(c)}
	g["root"].(map[string]any)["deps"] = map[string]any{"child": "child", "other": "other"}
	return g
}
func capture(t *testing.T, r *build.Runtime[*rebuildNode]) *rebuildNode {
	t.Helper()
	var p *rebuildNode
	if err := r.Use(context.Background(), func(v *rebuildNode) error { p = v; return nil }); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRebuildUpdatesDependentsAndReusesOtherDependencies(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	report, err := r.UpdateInstance(ctx, "child", definition(4))
	if err != nil || !report.Committed {
		t.Fatalf("%+v %v", report, err)
	}
	now := capture(t, r)
	if now == old || now.child == old.child || now.other != old.other || now.child.cfg.Value != 4 {
		t.Fatal("incorrect rebuild closure")
	}
	if old.closed.Load() != 1 || old.child.closed.Load() != 1 || old.other.closed.Load() != 0 {
		t.Fatal("incorrect resource ownership")
	}
	report, err = r.Update(ctx, graph(1, 4, 3))
	if err != nil || report.Committed || capture(t, r) != now {
		t.Fatal("no-op rebuilt graph")
	}
}
func TestRebuildPreflightAndCandidateFailurePreserveOldGraph(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	for _, field := range []string{"fail", "prepareFail", "unknown"} {
		g := graph(9, 4, 3)
		g["root"].(map[string]any)["config"].(map[string]any)[field] = true
		report, err := r.Update(ctx, g)
		if err == nil || report.Committed || capture(t, r) != old {
			t.Fatalf("%s: %+v %v", field, report, err)
		}
		if old.closed.Load() != 0 || old.child.closed.Load() != 0 || old.other.closed.Load() != 0 {
			t.Fatal("failed update closed live resource")
		}
	}
	if _, err = r.Update(ctx, graph(9, 4, 3)); err != nil {
		t.Fatal(err)
	}
	if capture(t, r).cfg.Value != 9 {
		t.Fatal("retry failed")
	}
}
func TestRebuildStructuralChanges(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	g := map[string]any{"root": definition(1), "new": definition(8)}
	g["root"].(map[string]any)["deps"] = map[string]any{"child": "new"}
	report, err := r.Update(ctx, g)
	if err != nil || !report.Committed {
		t.Fatalf("%+v %v", report, err)
	}
	now := capture(t, r)
	if now.child.cfg.Value != 8 || now.other != nil {
		t.Fatal("new dependency graph")
	}
	for _, p := range []*rebuildNode{old, old.child, old.other} {
		if p.closed.Load() != 1 {
			t.Fatal("removed resources not closed")
		}
	}
}
func TestRebuildEffectiveConfigurationPreservesNilEmptyAndLargeInteger(t *testing.T) {
	ctx := context.Background()
	g := map[string]any{"root": definition(9007199254740993)}
	r, err := build.Open[*rebuildNode](ctx, g, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	if old.cfg.Value != 9007199254740993 {
		t.Fatal("integer rounded")
	}
	def := definition(9007199254740993)
	def["config"].(map[string]any)["values"] = []string{}
	def["config"].(map[string]any)["labels"] = map[string]string{}
	report, err := r.UpdateInstance(ctx, "root", def)
	if err != nil || !report.Committed {
		t.Fatal("nil and empty compared equal")
	}
	now := capture(t, r)
	if now.cfg.Values == nil || now.cfg.Labels == nil {
		t.Fatal("explicit empty lost")
	}
	report, err = r.UpdateInstance(ctx, "root", def)
	if err != nil || report.Committed || capture(t, r) != now {
		t.Fatal("equivalent config rebuilt")
	}
}
func TestRebuildDefaultEquivalence(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, map[string]any{"root": definition(0)}, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	report, err := r.UpdateInstance(ctx, "root", definition(10))
	if err != nil || report.Committed || capture(t, r) != old {
		t.Fatal("default equivalence")
	}
}
func TestRebuildWaitsForUseBeforePublishing(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	used := make(chan error, 1)
	go func() {
		used <- r.Use(ctx, func(p *rebuildNode) error {
			close(entered)
			<-release
			if p.closed.Load() != 0 || p.child.cfg.Value != 2 {
				return errors.New("old scope changed")
			}
			return nil
		})
	}()
	<-entered
	updated := make(chan error, 1)
	go func() { _, err := r.UpdateInstance(ctx, "child", definition(4)); updated <- err }()
	select {
	case err := <-updated:
		t.Fatalf("did not drain: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-used; err != nil {
		t.Fatal(err)
	}
	if err := <-updated; err != nil {
		t.Fatal(err)
	}
	if capture(t, r).child.cfg.Value != 4 {
		t.Fatal("not published")
	}
}
func TestRebuildCleanupFailureStillCommitted(t *testing.T) {
	ctx := context.Background()
	g := graph(1, 2, 3)
	g["child"].(map[string]any)["config"].(map[string]any)["closeFail"] = true
	r, err := build.Open[*rebuildNode](ctx, g, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	report, err := r.UpdateInstance(ctx, "child", definition(4))
	if err == nil || !report.Committed || len(report.CleanupErrors) == 0 || report.Failure != nil || capture(t, r).child.cfg.Value != 4 {
		t.Fatalf("%+v %v", report, err)
	}
	report, err = r.UpdateInstance(ctx, "child", definition(4))
	if err != nil || report.Committed {
		t.Fatal("committed update repeated")
	}
}
func TestRebuildCloseAndConcurrentUpdates(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(v int) {
			defer wg.Done()
			if _, err := r.UpdateInstance(ctx, "child", definition(int64(v+20))); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	last := capture(t, r)
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*rebuildNode{last, last.child, last.other} {
		if p.closed.Load() != 1 {
			t.Fatal("close count")
		}
	}
	if err = r.Use(ctx, func(*rebuildNode) error { return nil }); !errors.Is(err, build.ErrClosed) {
		t.Fatal(err)
	}
	if _, err = r.Update(ctx, graph(1, 2, 3)); !errors.Is(err, build.ErrClosed) {
		t.Fatal(err)
	}
}

func TestRebuildInputDetachedAndInactiveDefinitions(t *testing.T) {
	ctx := context.Background()
	g := graph(1, 2, 3)
	g["inactive"] = definition(9)
	r, err := build.Open[*rebuildNode](ctx, g, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	g["child"].(map[string]any)["config"].(map[string]any)["value"] = int64(99)
	report, err := r.Update(ctx, graph(1, 2, 3))
	if err != nil || report.Committed {
		t.Fatal("caller mutation changed config snapshot")
	}
	g = graph(1, 2, 3)
	g["inactive"] = definition(8)
	if _, err = r.Update(ctx, g); err != nil {
		t.Fatal(err)
	}
	if _, err = r.UpdateInstance(ctx, "inactive", definition(7)); !errors.Is(err, build.ErrInactiveInstance) {
		t.Fatal(err)
	}
	if _, err = r.UpdateInstance(ctx, "unknown", definition(7)); err == nil {
		t.Fatal("unknown target")
	}
}
func TestRebuildExplicitEmptyDepsDropsBinding(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := capture(t, r)
	def := definition(1)
	def["deps"] = map[string]any{}
	report, err := r.UpdateInstance(ctx, "root", def)
	if err != nil || !report.Committed {
		t.Fatal(err)
	}
	if capture(t, r).child != nil || old.child.closed.Load() != 1 {
		t.Fatal("explicit dependency removal ignored")
	}
}

type implementation interface{ Number() int }
type implementationA struct{ N int }

func (a *implementationA) Number() int { return a.N }

type implementationB struct{ N int }

func (b *implementationB) Number() int { return b.N }

type interfaceConsumer struct{ dep implementation }
type interfaceDeps struct {
	Dep implementation `json:"dep"`
}

func init() {
	pluginkit.Register("test/rebuild-a", func() (*implementationA, error) { return &implementationA{1}, nil })
	pluginkit.Register("test/rebuild-b", func() (*implementationB, error) { return &implementationB{2}, nil })
	pluginkit.Register("test/rebuild-consumer", func(_ struct{}, d interfaceDeps) (*interfaceConsumer, error) { return &interfaceConsumer{d.Dep}, nil })
}
func TestRebuildCrossKindWithNoReplacementProtocol(t *testing.T) {
	ctx := context.Background()
	g := map[string]any{"root": map[string]any{"use": "test/rebuild-consumer", "deps": map[string]any{"dep": "dep"}}, "dep": map[string]any{"use": "test/rebuild-a"}}
	r, err := build.Open[*interfaceConsumer](ctx, g, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	report, err := r.UpdateInstance(ctx, "dep", map[string]any{"use": "test/rebuild-b"})
	if err != nil || !report.Committed {
		t.Fatal(err)
	}
	if err = r.Use(ctx, func(root *interfaceConsumer) error {
		if root.dep.Number() != 2 {
			t.Fatal("not new implementation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root, err := build.Open[implementation](ctx, map[string]any{"root": map[string]any{"use": "test/rebuild-a"}}, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err = root.UpdateInstance(ctx, "root", map[string]any{"use": "test/rebuild-b"}); err != nil {
		t.Fatal(err)
	}
	if err = root.Use(ctx, func(p implementation) error {
		if p.Number() != 2 {
			t.Fatal("root kind did not change")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type cleanupProbe struct {
	name             string
	deps             []*cleanupProbe
	prepared, closed atomic.Int32
	bad              bool
}
type cleanupConfig struct {
	Name string `json:"name"`
	Bad  bool   `json:"bad"`
}
type cleanupDeps struct {
	Children []*cleanupProbe `json:"children,omitempty"`
}

var probes struct {
	sync.Mutex
	all   []*cleanupProbe
	order []string
}

func init() {
	pluginkit.Register("test/rebuild-probe", func(c cleanupConfig, d cleanupDeps) (*cleanupProbe, error) {
		p := &cleanupProbe{name: c.Name, deps: d.Children, bad: c.Bad}
		probes.Lock()
		probes.all = append(probes.all, p)
		probes.Unlock()
		return p, nil
	})
}
func (p *cleanupProbe) Prepare(context.Context) error {
	p.prepared.Add(1)
	if p.bad {
		return errors.New("prepare")
	}
	return nil
}
func (p *cleanupProbe) Close(context.Context) error {
	for _, dep := range p.deps {
		if dep.closed.Load() != 0 {
			return errors.New("dependency closed too early")
		}
	}
	p.closed.Add(1)
	probes.Lock()
	probes.order = append(probes.order, p.name)
	probes.Unlock()
	return nil
}
func TestRebuildFailedCandidateCleansOnlyNewObjectsInReverseOrder(t *testing.T) {
	probes.Lock()
	probes.all = nil
	probes.order = nil
	probes.Unlock()
	ctx := context.Background()
	def := func(name string, bad bool) map[string]any {
		return map[string]any{"use": "test/rebuild-probe", "config": map[string]any{"name": name, "bad": bad}}
	}
	g := map[string]any{"root": def("old-root", false), "child": def("old-child", false), "shared": def("shared", false)}
	g["root"].(map[string]any)["deps"] = map[string]any{"children": []any{"child", "shared"}}
	r, err := build.Open[*cleanupProbe](ctx, g, "root")
	if err != nil {
		t.Fatal(err)
	}
	g["root"].(map[string]any)["config"] = map[string]any{"name": "new-root", "bad": true}
	g["child"] = def("new-child", false)
	report, err := r.Update(ctx, g)
	if err == nil || report.Committed {
		t.Fatal("expected failed staging")
	}
	probes.Lock()
	all := append([]*cleanupProbe(nil), probes.all...)
	order := append([]string(nil), probes.order...)
	probes.Unlock()
	if len(all) != 5 || len(order) != 2 || order[0] != "new-root" || order[1] != "new-child" {
		t.Fatalf("created=%d cleanup=%v", len(all), order)
	}
	for _, p := range all[:3] {
		if p.closed.Load() != 0 {
			t.Fatal("old graph closed")
		}
	}
	for _, p := range all[3:] {
		if p.closed.Load() != 1 {
			t.Fatal("candidate leak")
		}
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.closed.Load() != 1 {
			t.Fatal("close count")
		}
	}
}

type transitionProbe struct {
	version int
	closed  atomic.Int32
}

var transitions struct {
	sync.Mutex
	prepare func(*transitionProbe)
	close   func(*transitionProbe)
	all     []*transitionProbe
}

func init() {
	pluginkit.Register("test/rebuild-transition", func(c struct {
		Version int `json:"version"`
	}) (*transitionProbe, error) {
		p := &transitionProbe{version: c.Version}
		transitions.Lock()
		transitions.all = append(transitions.all, p)
		transitions.Unlock()
		return p, nil
	})
}
func (p *transitionProbe) Prepare(context.Context) error {
	transitions.Lock()
	hook := transitions.prepare
	transitions.Unlock()
	if hook != nil {
		hook(p)
	}
	return nil
}
func (p *transitionProbe) Close(context.Context) error {
	p.closed.Add(1)
	transitions.Lock()
	hook := transitions.close
	transitions.Unlock()
	if hook != nil {
		hook(p)
	}
	return nil
}
func transitionGraph(version int) map[string]any {
	return map[string]any{"root": map[string]any{"use": "test/rebuild-transition", "config": map[string]any{"version": version}}}
}
func resetTransitions() {
	transitions.Lock()
	transitions.prepare = nil
	transitions.close = nil
	transitions.all = nil
	transitions.Unlock()
}
func TestRebuildNewCallsContinueWhileOldGraphCleans(t *testing.T) {
	resetTransitions()
	defer resetTransitions()
	ctx := context.Background()
	r, err := build.Open[*transitionProbe](ctx, transitionGraph(1), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cleaning, release := make(chan struct{}), make(chan struct{})
	transitions.Lock()
	transitions.close = func(p *transitionProbe) {
		if p.version == 1 {
			close(cleaning)
			<-release
		}
	}
	transitions.Unlock()
	done := make(chan error, 1)
	go func() {
		report, err := r.Update(ctx, transitionGraph(2))
		if !report.Committed {
			t.Error("not published")
		}
		done <- err
	}()
	<-cleaning
	used := make(chan error, 1)
	go func() {
		used <- r.Use(ctx, func(p *transitionProbe) error {
			if p.version != 2 {
				return errors.New("wrong graph")
			}
			return nil
		})
	}()
	select {
	case err := <-used:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Error("old cleanup blocked new business calls")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestRebuildCancellationAfterPreparationCleansCandidate(t *testing.T) {
	resetTransitions()
	defer resetTransitions()
	ctx := context.Background()
	r, err := build.Open[*transitionProbe](ctx, transitionGraph(1), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	prepared := make(chan struct{})
	transitions.Lock()
	transitions.prepare = func(p *transitionProbe) {
		if p.version == 2 {
			close(prepared)
		}
	}
	transitions.Unlock()
	entered, release := make(chan struct{}), make(chan struct{})
	used := make(chan error, 1)
	go func() { used <- r.Use(ctx, func(*transitionProbe) error { close(entered); <-release; return nil }) }()
	<-entered
	cancelCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		report, err := r.Update(cancelCtx, transitionGraph(2))
		if report.Committed {
			t.Error("committed cancelled graph")
		}
		done <- err
	}()
	<-prepared
	cancel()
	// The old use remains pinned: publication cannot proceed despite cancellation.
	close(release)
	if err := <-used; err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	transitions.Lock()
	all := append([]*transitionProbe(nil), transitions.all...)
	transitions.Unlock()
	if len(all) != 2 || all[0].closed.Load() != 0 || all[1].closed.Load() != 1 {
		t.Fatal("incorrect candidate cleanup")
	}
	if err = r.Use(ctx, func(p *transitionProbe) error {
		if p.version != 1 {
			t.Error("old graph changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type nilPlugin struct{ X int }

func init() { pluginkit.Register("test/rebuild-nil", func() (*nilPlugin, error) { return nil, nil }) }
func TestRebuildRejectsNilRoot(t *testing.T) {
	if _, err := build.Open[*nilPlugin](context.Background(), map[string]any{"root": map[string]any{"use": "test/rebuild-nil"}}, "root"); err == nil {
		t.Fatal("accepted nil managed object")
	}
}

func TestRebuildReportSeparatesPlanFromFailure(t *testing.T) {
	ctx := context.Background()
	r, err := build.Open[*rebuildNode](ctx, graph(1, 2, 3), "root")
	if err != nil {
		t.Fatal(err)
	}
	var closeRuntime func() error = r.Close
	defer closeRuntime()
	next := graph(9, 4, 3)
	next["root"].(map[string]any)["config"].(map[string]any)["fail"] = true
	report, err := r.Update(ctx, next)
	if err == nil || report.Committed || report.Failure == nil || report.Failure.ID != "root" || report.Failure.Err == nil {
		t.Fatalf("%+v %v", report, err)
	}
	actions := map[string]build.UpdateAction{}
	for _, change := range report.Changes {
		actions[change.ID] = change.Action
	}
	if actions["child"] != build.Rebuilt || actions["root"] != build.Rebuilt || actions["other"] != build.Unchanged {
		t.Fatalf("plan overwritten by execution failure: %v", actions)
	}
	report, err = r.Update(ctx, graph(1, 2, 3))
	if err != nil || report.Committed || report.Failure != nil {
		t.Fatalf("no-op: %+v %v", report, err)
	}
}

var lifecycleSentinel = errors.New("lifecycle sentinel")

type metadataConfig struct {
	Cancel bool `json:"cancel"`
}
type metadataNode struct{ cancel bool }

func (n *metadataNode) Prepare(context.Context) error {
	if n.cancel {
		return context.Canceled
	}
	return lifecycleSentinel
}
func (n *metadataNode) Close(context.Context) error {
	if n.cancel {
		return context.Canceled
	}
	return lifecycleSentinel
}
func init() {
	pluginkit.Register("test/lifecycle-metadata", func(c metadataConfig) (*metadataNode, error) { return &metadataNode{cancel: c.Cancel}, nil })
}
func errorStages(err error, out map[build.Stage]*build.Error) {
	if e, ok := err.(*build.Error); ok {
		out[e.Stage] = e
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range multi.Unwrap() {
			errorStages(e, out)
		}
	} else if single, ok := err.(interface{ Unwrap() error }); ok {
		errorStages(single.Unwrap(), out)
	}
}
func TestManagedLifecycleErrorMetadata(t *testing.T) {
	_, err := build.Open[any](context.Background(), map[string]any{"main": map[string]any{"use": "test/lifecycle-metadata"}}, "main")
	if !errors.Is(err, lifecycleSentinel) {
		t.Fatalf("lost sentinel: %v", err)
	}
	stages := map[build.Stage]*build.Error{}
	errorStages(err, stages)
	for _, stage := range []build.Stage{build.StagePrepare, build.StageClose} {
		e := stages[stage]
		if e == nil || e.ID != "main" || e.Use != "test/lifecycle-metadata" {
			t.Fatalf("missing metadata %s: %#v", stage, e)
		}
	}
}
func TestManagedCancelAndCleanupError(t *testing.T) {
	_, err := build.Open[any](context.Background(), map[string]any{"main": map[string]any{"use": "test/lifecycle-metadata", "config": map[string]any{"cancel": true}}}, "main")
	stages := map[build.Stage]*build.Error{}
	errorStages(err, stages)
	if stages[build.StageClose] == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cleanup cancellation: %v", err)
	}
}

type contextFailureNode struct{ cancel context.CancelFunc }

func (n *contextFailureNode) Prepare(ctx context.Context) error { n.cancel(); return ctx.Err() }
func (n *contextFailureNode) Close(context.Context) error       { return nil }
func TestManagedPrepareContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Keep this kind independent of repeated test runs in the same process.
	kind := fmt.Sprintf("test/prepare-context/%d", contextKindID.Add(1))
	pluginkit.Register(kind, func() (*contextFailureNode, error) { return &contextFailureNode{cancel: cancel}, nil })
	_, err := build.Open[any](ctx, map[string]any{"main": map[string]any{"use": kind}}, "main")
	var e *build.Error
	if !errors.As(err, &e) || e.ContextError() != context.Canceled {
		t.Fatalf("missing originating context: %v", err)
	}
}

var contextKindID atomic.Int64
