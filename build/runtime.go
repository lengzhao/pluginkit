package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/lengzhao/pluginkit"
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

type managedRecord struct {
	id    string
	use   string
	value any
}
type managedGraph[T any] struct {
	root    T
	plan    *plan
	records map[string]*managedRecord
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
	next, _, created, err := stageManagedGraph[T](ctx, p, configs, nil)
	if err != nil {
		_, cleanup := closeRecords(created)
		return nil, errors.Join(err, cleanup)
	}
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
	next, report, created, err := stageManagedGraph(ctx, p, configs, r.current)
	if err != nil {
		var cleanupErr error
		report.CleanupErrors, cleanupErr = closeRecords(created)
		return report, errors.Join(err, cleanupErr)
	}
	// With a fixed root, removing a reachable node necessarily changes a
	// surviving consumer, so every active graph change creates a new record.
	if len(created) == 0 {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		r.definitions = defs
		return report, nil
	}
	// Writer intent prevents new Use callbacks from entering while old ones drain.
	r.gate.Lock()
	if err := ctx.Err(); err != nil {
		r.gate.Unlock()
		var cleanupErr error
		report.CleanupErrors, cleanupErr = closeRecords(created)
		return report, errors.Join(err, cleanupErr)
	}
	old := r.current
	r.current = next
	r.definitions = defs
	report.Committed = true
	r.gate.Unlock()
	// New business calls proceed while old owned resources are released. The
	// operation mutex keeps the next update/Close from racing this cleanup.
	var retired []*managedRecord
	for _, n := range old.plan.steps {
		record := old.records[n.use.ID]
		if record != next.records[n.use.ID] {
			retired = append(retired, record)
		}
	}
	report.CleanupErrors, err = closeRecords(retired)
	return report, err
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
	records := make([]*managedRecord, 0, len(graph.plan.steps))
	for _, n := range graph.plan.steps {
		records = append(records, graph.records[n.use.ID])
	}
	_, r.closeErr = closeRecords(records)
	return r.closeErr
}

// stageManagedGraph constructs only changed nodes and their consumers. The
// dependency-first order lets invalidation propagate without a separate reverse
// graph: any rebuilt dependency causes its consumer to rebuild.
func stageManagedGraph[T any](ctx context.Context, p *plan, configs map[string]any, old *managedGraph[T]) (*managedGraph[T], UpdateReport, []*managedRecord, error) {
	// Prepared constructor arguments are staging-only data, including nodes whose
	// existing instances are reused. Never retain constructor-owned work buffers.
	defer func() {
		for _, n := range p.steps {
			n.preparedConfig = reflect.Value{}
		}
	}()

	next := &managedGraph[T]{plan: p, records: map[string]*managedRecord{}, configs: configs}
	oldNodes := map[string]*node{}
	if old != nil {
		for _, n := range old.plan.steps {
			oldNodes[n.use.ID] = n
		}
	}
	rebuild := map[string]bool{}
	report := UpdateReport{}
	for _, n := range p.steps {
		prev := oldNodes[n.use.ID]
		dirty := prev == nil
		if prev != nil {
			dirty = prev.use.Use != n.use.Use || !reflect.DeepEqual(old.configs[n.use.ID], configs[n.use.ID]) || !sameJSON(prev.use.Deps, n.use.Deps)
		}
		ids, _ := collectDepIDs(n.use.Deps)
		for _, id := range ids {
			dirty = dirty || rebuild[id]
		}
		rebuild[n.use.ID] = dirty
		action := Unchanged
		if dirty {
			action = Rebuilt
			if prev == nil {
				action = Added
			}
		}
		report.Changes = append(report.Changes, InstanceChange{ID: n.use.ID, Action: action})
	}
	if old != nil {
		for _, n := range old.plan.steps {
			if _, exists := configs[n.use.ID]; !exists {
				report.Changes = append(report.Changes, InstanceChange{ID: n.use.ID, Action: Removed})
			}
		}
	}
	values := map[string]any{}
	var created []*managedRecord
	fail := func(index int, err error) (*managedGraph[T], UpdateReport, []*managedRecord, error) {
		report.Failure = &InstanceError{ID: p.steps[index].use.ID, Err: err}
		return nil, report, created, err
	}
	for i, n := range p.steps {
		if err := ctx.Err(); err != nil {
			return fail(i, err)
		}
		if !rebuild[n.use.ID] {
			record := old.records[n.use.ID]
			next.records[n.use.ID] = record
			values[n.use.ID] = record.value
			continue
		}
		value, err := construct(n, values)
		if err != nil {
			return fail(i, err)
		}
		// Reject obvious singleton aliases without closing an already owned live value.
		if old != nil {
			for _, record := range old.records {
				if sameObject(value, record.value) {
					return fail(i, fmt.Errorf("candidate %q aliases a live instance", n.use.ID))
				}
			}
		}
		for _, record := range created {
			if sameObject(value, record.value) {
				return fail(i, fmt.Errorf("candidate %q aliases another candidate", n.use.ID))
			}
		}
		record := &managedRecord{id: n.use.ID, use: n.use.Use, value: value}
		created = append(created, record)
		next.records[n.use.ID] = record
		values[n.use.ID] = value
		if isNil(value) {
			return fail(i, fmt.Errorf("candidate %q is nil", n.use.ID))
		}
		if n.want != nil {
			if err := checkRuntimeType(n.want, value, n.use); err != nil {
				return fail(i, err)
			}
		}
		if prep, ok := value.(pluginkit.Preparer); ok {
			if err := prep.Prepare(ctx); err != nil {
				return fail(i, assembleErr(n.field, n.use.Use, n.use.ID, StagePrepare, &prepareFailure{err: err, contextErr: ctx.Err()}))
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return fail(len(p.steps)-1, err)
	}
	root, ok := values[p.steps[len(p.steps)-1].use.ID].(T)
	// The root is the final node for a single-root reachable DAG.
	if !ok {
		return fail(len(p.steps)-1, errors.New("managed root has incompatible runtime type"))
	}
	next.root = root
	return next, report, created, nil
}

func prepareManagedPlan[T any](rootID string, defs map[string]config.PluginUse) (*plan, map[string]any, error) {
	p, err := compileRootPlan(rootID, reflect.TypeOf((*T)(nil)).Elem(), defs)
	if err != nil {
		return nil, nil, err
	}
	configs := map[string]any{}
	byID := map[string]*node{}
	for _, n := range p.steps {
		byID[n.use.ID] = n
	}
	for _, n := range p.steps {
		if n.spec.ConfigType != nil {
			v, err := prepareConfig(n)
			if err != nil {
				return nil, nil, err
			}
			if snapshot, ok := snapshotConfig(v); ok {
				configs[n.use.ID] = snapshot.Interface()
				n.preparedConfig = v
			} else {
				// Preserve legacy preparation for configs whose private/opaque state
				// cannot be copied safely. Constructors never receive the snapshot.
				configs[n.use.ID] = v.Interface()
			}
		} else {
			if len(n.use.Config) > 0 {
				return nil, nil, fmt.Errorf("instance %q does not take config", n.use.ID)
			}
			configs[n.use.ID] = nil
		}
		if n.spec.DepsType == nil {
			if len(n.use.Deps) > 0 {
				return nil, nil, fmt.Errorf("instance %q does not take deps", n.use.ID)
			}
			continue
		}
		typ := n.spec.DepsType
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		_, fields, err := inspectTarget(reflect.New(typ).Interface())
		if err != nil {
			return nil, nil, err
		}
		seen := map[string]bool{}
		for _, f := range fields {
			seen[f.jsonName] = true
			raw, ok := n.use.Deps[f.jsonName]
			if !ok {
				if f.optional {
					continue
				}
				return nil, nil, fmt.Errorf("instance %q missing dep %q", n.use.ID, f.jsonName)
			}
			ids, err := depValues(raw)
			if err != nil {
				return nil, nil, err
			}
			if !f.slice && len(ids) != 1 {
				return nil, nil, fmt.Errorf("dep %q needs exactly one instance", f.jsonName)
			}
			for _, id := range ids {
				dep := byID[id]
				if dep == nil {
					return nil, nil, fmt.Errorf("unknown dependency %q", id)
				}
				if err := staticTypeCheck(f.elemType, dep.spec.ReturnType, dep.use); err != nil {
					return nil, nil, err
				}
			}
		}
		for key := range n.use.Deps {
			if !seen[key] {
				return nil, nil, fmt.Errorf("instance %q has unknown dep %q", n.use.ID, key)
			}
		}
	}
	return p, configs, nil
}

// closeRecords accepts construction order and closes in reverse. Every record is
// owned by exactly one active/candidate graph here; reused records are excluded.
func closeRecords(records []*managedRecord) ([]InstanceError, error) {
	var cleanup []InstanceError
	var errs []error
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if err := closeRuntimeValue(record.value); err != nil {
			cleanup = append(cleanup, InstanceError{ID: record.id, Err: err})
			errs = append(errs, assembleErr(record.id, record.use, record.id, StageClose, err))
		}
	}
	return cleanup, errors.Join(errs...)
}
func closeRuntimeValue(value any) error {
	if isNil(value) {
		return nil
	}
	if c, ok := value.(pluginkit.Closer); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return c.Close(ctx)
	}
	return nil
}
func runtimeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
func sameObject(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	return av.Type() == bv.Type() && av.Kind() == reflect.Pointer && av.Type().Elem().Size() != 0 && av.Pointer() == bv.Pointer()
}
func sameJSON(a, b any) bool {
	x, e1 := json.Marshal(a)
	y, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && string(x) == string(y)
}
func copyDefinitions(in map[string]config.PluginUse) (map[string]config.PluginUse, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var out map[string]config.PluginUse
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}
