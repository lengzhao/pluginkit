package build

import (
	"context"
	"errors"
	"fmt"
	"github.com/lengzhao/pluginkit"
	"reflect"
)

// InstanceInfo labels diagnostics; Use need not name a registered plugin.
type InstanceInfo struct {
	ID  string
	Use string
}

// WithInstance creates, prepares, uses and closes one fresh owned instance.
// It does not look up kinds, decode config or automatically invoke Runnable.Run.
// A factory error transfers no ownership, even if it also returns a value.
// Successful values must be independently owned, never borrowed; they must not
// escape use. There is no cross-scope alias detection. Nil ctx means Background.
// Failures expose OperationError. Callback panics attempt cleanup then propagate;
// constructor, Prepare and Close panic guarantees are unchanged from WithRoot.
func WithInstance[T any](ctx context.Context, info InstanceInfo, create func() (T, error), use func(context.Context, T) error) error {
	meta := failureMeta{stage: StageResolve, field: info.ID, id: info.ID, use: info.Use, annotate: true}
	fail := func(cause error) error {
		f := captureFailure(meta, cause, nil, roleOrdinary)
		return (operationOutcome{primary: &f}).operationError()
	}
	if use == nil {
		return fail(errors.New("pluginkit: nil root callback"))
	}
	if info.ID == "" {
		return fail(errors.New("instance id is required"))
	}
	if create == nil {
		return fail(errors.New("pluginkit: nil instance factory"))
	}
	return runRootScope(ctx, meta, func(scope context.Context) (scopeStart[T], *failureRecord) {
		ready := scopeStart[T]{owned: &recordOwner{}, useMeta: failureMeta{stage: StageUse, field: info.ID, id: info.ID, use: info.Use, annotate: true}}
		failure := func(stage Stage, cause error, role failureRole) (scopeStart[T], *failureRecord) {
			m := ready.useMeta
			m.stage = stage
			f := captureFailure(m, cause, scope.Err(), role)
			return ready, &f
		}
		value, err := create()
		if err != nil {
			return failure(StageConstruct, err, roleOrdinary)
		}
		valueIsNil := isNil(value)
		if !valueIsNil {
			v := reflect.ValueOf(value)
			valueIsNil = v.Kind() == reflect.UnsafePointer && v.IsZero()
		}
		if valueIsNil {
			return failure(StageTypeCheck, fmt.Errorf("candidate %q is nil", info.ID), roleOrdinary)
		}
		ready.owned.add(&managedRecord{id: info.ID, use: info.Use, value: value})
		if prep, ok := any(value).(pluginkit.Preparer); ok {
			if err := prep.Prepare(scope); err != nil {
				return failure(StagePrepare, err, rolePrepare)
			}
		}
		if err := scope.Err(); err != nil {
			return failure(StageResolve, err, roleContext)
		}
		ready.root = value
		return ready, nil
	}, use)
}
