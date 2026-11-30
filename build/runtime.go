package build

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/lengzhao/pluginkit/config"
)

// UpdateAction is a planned change, independent of execution success.
type UpdateAction string

const (
	Unchanged UpdateAction = "unchanged"
	Rebuilt   UpdateAction = "rebuilt"
	Added     UpdateAction = "added"
	Removed   UpdateAction = "removed"
)

// InstanceChange describes one action in the candidate graph. Actions take effect
// only when UpdateReport.Committed is true; failures never rewrite this plan.
type InstanceChange struct {
	ID     string
	Action UpdateAction
}

// InstanceError identifies a staging or cleanup error.
type InstanceError struct {
	ID  string
	Err error
}

// UpdateReport separates planned changes from publication and execution errors.
// Failure identifies an instance whose staging failed; graph-level validation or
// publication errors are returned directly. CleanupErrors may occur before or
// after publication. A no-op returns Committed=false, Failure=nil and nil error.
type UpdateReport struct {
	Committed     bool
	Changes       []InstanceChange
	Failure       *InstanceError
	CleanupErrors []InstanceError
}

var (
	ErrClosed           = errors.New("pluginkit runtime is closed")
	ErrInactiveInstance = errors.New("pluginkit instance is not in the active root graph")
)

type managedGraph[T any] struct {
	root    T
	plan    *plan
	records map[string]*managedRecord
	owner   *recordOwner
	configs map[string]any // separate typed, defaulted snapshots; never given to New
}

// Runtime owns a root graph. Use pins it until its callback returns; updates build
// affected instances and their transitive consumers, then publish at a quiescent
// point. It never changes an existing plugin in place. Do not copy a Runtime or
// synchronously re-enter its methods from Use, constructors or lifecycle hooks.
// Mutex waits cannot be cancelled; context is checked after waits. Zero is invalid.
type Runtime[T any] struct {
	operation   sync.Mutex
	gate        sync.RWMutex
	rootID      string
	definitions map[string]config.PluginUse // normalized, detached full config
	current     *managedGraph[T]
	closed      bool
	closeErr    error
}

// Open creates and prepares the root-reachable graph. No original root pointer is
// exported: access the current root through Use. Unreachable definitions are saved
// but not constructed, matching Build's scope. Existing Build semantics are intact.
func Open[T any](ctx context.Context, graph map[string]any, rootID string) (*Runtime[T], error) {
	ctx = runtimeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defs, err := parseGraph(graph)
	if err != nil {
		return nil, err
	}
	defs, err = copyDefinitions(defs)
	if err != nil {
		return nil, err
	}
	p, configs, err := prepareManagedPlan[T](rootID, defs)
	if err != nil {
		return nil, err
	}
	stage, failure := stageRoot[T](ctx, p, nil, nil)
	if failure != nil {
		return nil, (operationOutcome{primary: failure, cleanup: stage.owned.close()}).legacyError()
	}
	next := &managedGraph[T]{root: stage.root, plan: p, records: stage.records, configs: configs, owner: stage.owned}
	return &Runtime[T]{rootID: rootID, definitions: defs, current: next}, nil
}

// RootInfo returns the configured root ID and the active plugin kind, without
// exposing the root object. After Close, the kind is empty. Like other Runtime
// methods it must not be called synchronously from a Use callback.
func (r *Runtime[T]) RootInfo() (id, kind string) {
	r.gate.RLock()
	defer r.gate.RUnlock()
	if r.current == nil {
		return r.rootID, ""
	}
	steps := r.current.plan.steps
	return r.rootID, steps[len(steps)-1].use.Use
}

// Use runs fn against one complete graph and pins all its dependencies until fn
// returns. Concurrent callbacks are allowed; plugins retain their normal thread
// safety contracts. Root, dependencies, streams and other resource-using values
// must not escape fn. Consume/close streams inside fn, including their goroutines.
// For background workers and exclusive resources an explicit lifecycle adapter or
// host restart may be necessary; swapping a graph cannot migrate arbitrary state.
func (r *Runtime[T]) Use(ctx context.Context, fn func(T) error) error {
	ctx = runtimeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	r.gate.RLock()
	defer r.gate.RUnlock()
	if r.closed {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if fn == nil {
		return errors.New("pluginkit runtime: nil Use callback")
	}
	return fn(r.current.root)
}

// Update accepts the complete desired configuration. Changed nodes, their new
// consumers and newly reachable nodes are built in dependency order. Unaffected
// objects are reused. Membership, bindings and kind may change if the new graph
// satisfies its actual consumer/root types. All publication goes through Use's gate.
func (r *Runtime[T]) Update(ctx context.Context, graph map[string]any) (UpdateReport, error) {
	r.operation.Lock()
	defer r.operation.Unlock()
	if r.closed {
		return UpdateReport{}, ErrClosed
	}
	defs, err := parseGraph(graph)
	if err != nil {
		return UpdateReport{}, err
	}
	return r.updateLocked(runtimeContext(ctx), defs)
}

// UpdateInstance edits one existing active instance's complete definition. Omitted
// deps keep its current bindings; explicit deps replace them. Inline definitions
// are merged into the desired graph. Consumers may be reconstructed too; the
// report shows that impact. Use Update to add/remove top-level definitions.
func (r *Runtime[T]) UpdateInstance(ctx context.Context, id string, definition any) (UpdateReport, error) {
	r.operation.Lock()
	defer r.operation.Unlock()
	if r.closed {
		return UpdateReport{}, ErrClosed
	}
	old, ok := r.definitions[id]
	if !ok {
		return UpdateReport{}, fmt.Errorf("unknown instance %q", id)
	}
	if _, active := r.current.records[id]; !active {
		return UpdateReport{}, fmt.Errorf("%w: %q", ErrInactiveInstance, id)
	}
	parsed, err := parseGraph(map[string]any{id: definition})
	if err != nil {
		return UpdateReport{}, err
	}
	if !hasManagedDeps(definition) {
		use := parsed[id]
		use.Deps = old.Deps
		parsed[id] = use
	}
	defs := make(map[string]config.PluginUse, len(r.definitions)+len(parsed))
	for k, v := range r.definitions {
		defs[k] = v
	}
	for k, v := range parsed {
		defs[k] = v
	}
	return r.updateLocked(runtimeContext(ctx), defs)
}
func hasManagedDeps(definition any) bool {
	if raw, ok := stringMap(definition); ok {
		_, present := raw["deps"]
		return present
	}
	switch raw := definition.(type) {
	case config.PluginUse:
		return raw.Deps != nil
	case *config.PluginUse:
		return raw != nil && raw.Deps != nil
	}
	return false
}

func (r *Runtime[T]) updateLocked(ctx context.Context, defs map[string]config.PluginUse) (UpdateReport, error) {
	if err := ctx.Err(); err != nil {
		return UpdateReport{}, err
	}
	defs, err := copyDefinitions(defs)
	if err != nil {
		return UpdateReport{}, err
	}
	p, configs, err := prepareManagedPlan[T](r.rootID, defs)
	if err != nil {
		return UpdateReport{}, err
	}
	borrowed, report := runtimeChanges(r.current, p, configs)
	stage, failure := stageRoot[T](ctx, p, borrowed, orderedRecords(r.current.plan, r.current.records))
	if failure != nil {
		report.Failure = &InstanceError{ID: failure.meta.id, Err: failure.legacyError()}
		cleanup := stage.owned.close()
		report.CleanupErrors = cleanupInstances(cleanup)
		return report, (operationOutcome{primary: failure, cleanup: cleanup}).legacyError()
	}
	if len(stage.owned.records) == 0 {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		r.definitions = defs
		return report, nil
	}
	transfer := partitionOwnership(r.current.owner, stage.owned, orderedRecords(p, stage.records))
	next := &managedGraph[T]{root: stage.root, plan: p, records: stage.records, configs: configs, owner: transfer.active}
	r.gate.Lock()
	if err := ctx.Err(); err != nil {
		r.gate.Unlock()
		f := captureFailure(failureMeta{}, err, ctx.Err(), roleContext)
		cleanup := stage.owned.close()
		report.CleanupErrors = cleanupInstances(cleanup)
		return report, (operationOutcome{primary: &f, cleanup: cleanup}).legacyError()
	}
	_, retired := transfer.commit()
	r.current = next
	r.definitions = defs
	report.Committed = true
	r.gate.Unlock()
	cleanup := retired.close()
	report.CleanupErrors = cleanupInstances(cleanup)
	return report, (operationOutcome{cleanup: cleanup}).legacyError()
}

// Close waits for Use callbacks, rejects future operations, and closes the current
// graph once in reverse dependency order. Each Close gets a fresh five-second
// cleanup context independent of caller cancellation. Cancellation is cooperative;
// neither mutex waits nor uncooperative cleanup have a hard deadline guarantee.
// Repeated Close returns the original error without repeating cleanup.
func (r *Runtime[T]) Close() error {
	r.operation.Lock()
	defer r.operation.Unlock()
	r.gate.Lock()
	if r.closed {
		r.gate.Unlock()
		return r.closeErr
	}
	r.closed = true
	graph := r.current
	r.current = nil
	r.gate.Unlock()
	r.closeErr = (operationOutcome{cleanup: graph.owner.close()}).legacyError()
	return r.closeErr
}
