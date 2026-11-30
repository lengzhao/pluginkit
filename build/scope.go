package build

import "context"

type scopeStart[T any] struct {
	root    T
	owned   *recordOwner
	useMeta failureMeta
}

// start freezes initialization failures before rollback; this controller owns
// cancellation and the use/cleanup boundary for both one-shot entry points.
func runRootScope[T any](ctx context.Context, resolveMeta failureMeta, start func(context.Context) (scopeStart[T], *failureRecord), use func(context.Context, T) error) (err error) {
	scopeCtx, cancel := context.WithCancel(runtimeContext(ctx))
	defer cancel()
	if e := scopeCtx.Err(); e != nil {
		f := captureFailure(resolveMeta, e, e, roleContext)
		return (operationOutcome{primary: &f}).operationError()
	}
	ready, primary := start(scopeCtx)
	if primary != nil {
		var cleanup []failureRecord
		if ready.owned != nil {
			cleanup = ready.owned.close()
		}
		return (operationOutcome{primary: primary, cleanup: cleanup}).operationError()
	}
	outcome := operationOutcome{}
	defer func() { cancel(); outcome.cleanup = ready.owned.close(); err = outcome.operationError() }()
	if e := scopeCtx.Err(); e != nil {
		f := captureFailure(ready.useMeta, e, e, roleContext)
		outcome.primary = &f
		return nil
	}
	e := use(scopeCtx, ready.root)
	observed := scopeCtx.Err()
	if e == nil {
		e = observed
	}
	if e != nil {
		f := captureFailure(ready.useMeta, e, observed, roleUse)
		outcome.primary = &f
	}
	return nil
}
