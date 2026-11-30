package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/config"
)

type managedRecord struct {
	id, use string
	value   any
}
type stagedGraph[T any] struct {
	root    T
	records map[string]*managedRecord
	owned   *recordOwner
}

func stageRoot[T any](ctx context.Context, p *plan, borrowed map[string]*managedRecord, live []*managedRecord) (*stagedGraph[T], *failureRecord) {
	defer func() {
		for _, n := range p.steps {
			n.preparedConfig = reflect.Value{}
			n.preparedDeps = nil
			n.depIDs = nil
			n.depsResolved = false
		}
	}()
	stage := &stagedGraph[T]{records: map[string]*managedRecord{}, owned: &recordOwner{}}
	values := map[string]any{}
	fail := func(n *node, cause error, role failureRole, stageName Stage) (*stagedGraph[T], *failureRecord) {
		f := captureFailure(failureMeta{stage: stageName, field: n.field, id: n.use.ID, use: n.use.Use, annotate: role == rolePrepare}, cause, ctx.Err(), role)
		return stage, &f
	}
	for _, n := range p.steps {
		if err := ctx.Err(); err != nil {
			return fail(n, err, roleContext, StageResolve)
		}
		if r, ok := borrowed[n.use.ID]; ok {
			stage.records[n.use.ID] = r
			values[n.use.ID] = r.value
			continue
		}
		value, err := construct(n, values)
		if err != nil {
			return fail(n, err, roleOrdinary, StageConstruct)
		}
		for _, r := range live {
			if sameObject(value, r.value) {
				return fail(n, fmt.Errorf("candidate %q aliases a live instance", n.use.ID), roleOrdinary, StageConstruct)
			}
		}
		for _, r := range stage.owned.records {
			if sameObject(value, r.value) {
				return fail(n, fmt.Errorf("candidate %q aliases another candidate", n.use.ID), roleOrdinary, StageConstruct)
			}
		}
		r := &managedRecord{id: n.use.ID, use: n.use.Use, value: value}
		stage.owned.add(r)
		stage.records[n.use.ID] = r
		values[n.use.ID] = value
		if isNil(value) {
			return fail(n, fmt.Errorf("candidate %q is nil", n.use.ID), roleOrdinary, StageTypeCheck)
		}
		if n.want != nil {
			if err := checkRuntimeType(n.want, value, n.use); err != nil {
				return fail(n, err, roleOrdinary, StageTypeCheck)
			}
		}
		if prep, ok := value.(pluginkit.Preparer); ok {
			if err := prep.Prepare(ctx); err != nil {
				return fail(n, err, rolePrepare, StagePrepare)
			}
		}
	}
	last := p.steps[len(p.steps)-1]
	if err := ctx.Err(); err != nil {
		return fail(last, err, roleContext, StageResolve)
	}
	root, ok := values[last.use.ID].(T)
	if !ok {
		return fail(last, errors.New("managed root has incompatible runtime type"), roleOrdinary, StageTypeCheck)
	}
	stage.root = root
	return stage, nil
}
func orderedRecords(p *plan, records map[string]*managedRecord) []*managedRecord {
	out := make([]*managedRecord, 0, len(p.steps))
	for _, n := range p.steps {
		out = append(out, records[n.use.ID])
	}
	return out
}
func prepareRootPlan[T any](rootID string, defs map[string]config.PluginUse) (*plan, error) {
	p, err := compileRootPlan(rootID, reflect.TypeOf((*T)(nil)).Elem(), defs)
	if err != nil {
		return nil, err
	}
	byID := map[string]*node{}
	for _, n := range p.steps {
		byID[n.use.ID] = n
	}
	for _, n := range p.steps {
		if n.spec.ConfigType != nil {
			v, err := prepareConfig(n)
			if err != nil {
				return nil, err
			}
			n.preparedConfig = v
		} else {
			if len(n.use.Config) > 0 {
				return nil, rootPlanError(n, StageDecode, fmt.Errorf("instance %q does not take config", n.use.ID))
			}
		}
		if n.spec.DepsType == nil {
			if len(n.use.Deps) > 0 {
				return nil, rootPlanError(n, StageDeps, fmt.Errorf("instance %q does not take deps", n.use.ID))
			}
			continue
		}
		typ := n.spec.DepsType
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		_, fields, err := inspectTarget(reflect.New(typ).Interface())
		if err != nil {
			return nil, rootPlanError(n, StageDeps, err)
		}
		seen := map[string]bool{}
		bindings := &dependencyPlan{}
		for _, f := range fields {
			seen[f.jsonName] = true
			raw, ok := n.use.Deps[f.jsonName]
			if !ok {
				if f.optional {
					continue
				}
				return nil, rootPlanError(n, StageDeps, fmt.Errorf("instance %q missing dep %q", n.use.ID, f.jsonName))
			}
			ids, err := depValues(raw)
			if err != nil {
				return nil, rootPlanError(n, StageDeps, err)
			}
			if !f.slice && len(ids) != 1 {
				return nil, rootPlanError(n, StageDeps, fmt.Errorf("dep %q needs exactly one instance", f.jsonName))
			}
			for _, id := range ids {
				dep := byID[id]
				if dep == nil {
					return nil, rootPlanError(n, StageDeps, fmt.Errorf("unknown dependency %q", id))
				}
				if err := staticTypeCheck(f.elemType, dep.spec.ReturnType, dep.use); err != nil {
					return nil, rootPlanError(n, StageDeps, err)
				}
			}
			bindings.bindings = append(bindings.bindings, dependencyBinding{index: f.index, name: f.jsonName, ids: ids})
		}
		for key := range n.use.Deps {
			if !seen[key] {
				return nil, rootPlanError(n, StageDeps, fmt.Errorf("instance %q has unknown dep %q", n.use.ID, key))
			}
		}
		n.preparedDeps = bindings
	}
	return p, nil
}

func sameObject(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	return av.Type() == bv.Type() && av.Kind() == reflect.Pointer && av.Type().Elem().Size() != 0 && av.Pointer() == bv.Pointer()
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

func runtimeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// planFailure carries diagnostic metadata only inside the shared preflight.
// Runtime strips it so legacy callers retain the original error type and text.
type planFailure struct {
	meta  failureMeta
	cause error
}

func (e *planFailure) Error() string { return fmt.Sprint(e.cause) }
func (e *planFailure) Unwrap() error { return e.cause }
func rootPlanError(n *node, stage Stage, cause error) error {
	return &planFailure{meta: failureMeta{stage: stage, field: n.field, id: n.use.ID, use: n.use.Use}, cause: cause}
}
