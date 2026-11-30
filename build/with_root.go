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
	ctx = runtimeContext(ctx)
	scopeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if e := scopeCtx.Err(); e != nil {
		return failure(e, e, roleContext)
	}
	defs, e := parseGraph(graph)
	if e != nil {
		return failure(e, scopeCtx.Err(), roleOrdinary)
	}
	defs, e = copyDefinitions(defs)
	if e != nil {
		return failure(e, scopeCtx.Err(), roleOrdinary)
	}
	p, e := prepareRootPlan[T](rootID, defs)
	if e != nil {
		if detail, ok := e.(*planFailure); ok {
			f := captureFailure(detail.meta, detail.cause, scopeCtx.Err(), roleOrdinary)
			return (operationOutcome{primary: &f}).operationError()
		}
		return failure(e, scopeCtx.Err(), roleOrdinary)
	}
	stage, primary := stageRoot[T](scopeCtx, p, nil, nil)
	if primary != nil {
		// Preserve Open's initialization rollback order: cleanup before releasing
		// the derived context. Classification was frozen before cleanup began.
		return (operationOutcome{primary: primary, cleanup: stage.owned.close()}).operationError()
	}
	outcome := operationOutcome{}
	defer func() { cancel(); outcome.cleanup = stage.owned.close(); err = outcome.operationError() }()
	root := p.steps[len(p.steps)-1]
	meta = failureMeta{stage: StageUse, field: rootID, id: rootID, use: root.use.Use, annotate: true}
	if e := scopeCtx.Err(); e != nil {
		f := captureFailure(meta, e, e, roleContext)
		outcome.primary = &f
		return nil
	}
	e = use(scopeCtx, stage.root)
	observed := scopeCtx.Err()
	if e == nil {
		e = observed
	}
	if e != nil {
		f := captureFailure(meta, e, observed, roleUse)
		outcome.primary = &f
	}
	return nil
}
