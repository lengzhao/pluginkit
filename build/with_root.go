package build

import (
	"context"
	"errors"
)

// WithRoot prepares a fresh root-reachable graph, invokes use at most once, then closes
// owned instances in reverse dependency order. The callback must finish all its
// resource-using work before returning; values must not escape its scope.
// It has no update handle, publication lock or comparison snapshots. A nil ctx
// means Background. rootID is required, and a nil callback is rejected before New.
// All returned failures are *OperationError; nil means execution and cleanup
// succeeded. Callback panics attempt cleanup and then propagate.
func WithRoot[T any](ctx context.Context, graph map[string]any, rootID string, use func(context.Context, T) error) (err error) {
	meta := failureMeta{stage: StageResolve, field: rootID, id: rootID}
	failure := func(cause, contextErr error, role failureRole) error {
		f := captureFailure(meta, cause, contextErr, role)
		return (operationOutcome{primary: &f}).operationError()
	}
	if use == nil {
		return failure(errors.New("pluginkit: nil root callback"), nil, roleOrdinary)
	}
	if rootID == "" {
		return failure(errors.New("root id is required"), nil, roleOrdinary)
	}
	return runRootScope(ctx, meta, func(scopeCtx context.Context) (scopeStart[T], *failureRecord) {
		fail := func(cause error) (scopeStart[T], *failureRecord) {
			f := captureFailure(meta, cause, scopeCtx.Err(), roleOrdinary)
			return scopeStart[T]{}, &f
		}
		defs, e := parseGraph(graph)
		if e != nil {
			return fail(e)
		}
		defs, e = copyDefinitions(defs)
		if e != nil {
			return fail(e)
		}
		p, e := prepareRootPlan[T](rootID, defs)
		if e != nil {
			if detail, ok := e.(*planFailure); ok {
				f := captureFailure(detail.meta, detail.cause, scopeCtx.Err(), roleOrdinary)
				return scopeStart[T]{}, &f
			}
			return fail(e)
		}
		stage, primary := stageRoot[T](scopeCtx, p, nil, nil)
		ready := scopeStart[T]{root: stage.root, owned: stage.owned}
		if primary != nil {
			return ready, primary
		}
		root := p.steps[len(p.steps)-1]
		ready.useMeta = failureMeta{stage: StageUse, field: rootID, id: rootID, use: root.use.Use, annotate: true}
		return ready, nil
	}, use)
}
