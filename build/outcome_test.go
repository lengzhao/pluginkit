package build

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

var outcomeBusiness = errors.New("business")
var outcomeCleanup = errors.New("cleanup")

func TestOperationErrorViews(t *testing.T) {
	p := captureFailure(failureMeta{stage: StageUse, id: "root", use: "app", annotate: true}, outcomeBusiness, nil, roleUse)
	c := captureFailure(failureMeta{stage: StageClose, id: "child", use: "store", annotate: true}, outcomeCleanup, nil, roleCleanup)
	op := operationOutcome{primary: &p, cleanup: []failureRecord{c, c}}.operationError()
	var result *OperationError
	if !errors.As(op, &result) {
		t.Fatal("missing operation error")
	}
	if !errors.Is(op, outcomeBusiness) || !errors.Is(op, outcomeCleanup) {
		t.Fatal("lost causes")
	}
	if len(result.Unwrap()) != 3 || result.CancellationOnly() {
		t.Fatal("invalid outcome")
	}
	list := result.CleanupErrors()
	var detail *Error
	if !errors.As(list[0].Err, &detail) || detail.Stage != StageClose || detail.ID != "child" || detail.Use != "store" {
		t.Fatal("lost cleanup metadata")
	}
	list[0] = InstanceError{ID: "changed"}
	if result.CleanupErrors()[0].ID != "child" {
		t.Fatal("mutable cleanup slice escaped")
	}
	if !errors.Is(result.PrimaryError(), outcomeBusiness) {
		t.Fatal("lost primary")
	}
}
func TestOperationErrorNilReceiver(t *testing.T) {
	var op *OperationError
	if op.PrimaryError() != nil || op.CleanupErrors() != nil || op.Unwrap() != nil || op.CancellationOnly() || op.Error() != "" {
		t.Fatal("invalid nil receiver")
	}
}
func TestOperationErrorUnwrapNoDuplicate(t *testing.T) {
	p := captureFailure(failureMeta{}, outcomeBusiness, nil, roleOrdinary)
	c := captureFailure(failureMeta{stage: StageClose, annotate: true}, outcomeCleanup, nil, roleCleanup)
	op := operationOutcome{primary: &p, cleanup: []failureRecord{c}}.operationError().(*OperationError)
	if got := op.Unwrap(); len(got) != 2 || !errors.Is(got[0], outcomeBusiness) || !errors.Is(got[1], outcomeCleanup) {
		t.Fatal(got)
	}
}
func TestCaptureFailureCancellation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cause, ctx error
		role       failureRole
		want       bool
	}{
		{"active", context.Canceled, nil, roleUse, false}, {"canceled", context.Canceled, context.Canceled, roleUse, true},
		{"prepare", fmt.Errorf("wrapped: %w", context.Canceled), context.Canceled, rolePrepare, true},
		{"check", context.Canceled, context.Canceled, roleContext, true},
		{"join", errors.Join(context.Canceled, context.Canceled), context.Canceled, roleUse, true},
		{"mixed", errors.Join(context.Canceled, outcomeBusiness), context.Canceled, roleUse, false},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded, roleUse, false},
		{"cleanup", context.Canceled, context.Canceled, roleCleanup, false}, {"construct", context.Canceled, context.Canceled, roleOrdinary, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := captureFailure(failureMeta{}, tc.cause, tc.ctx, tc.role)
			op := operationOutcome{primary: &p}.operationError().(*OperationError)
			if op.CancellationOnly() != tc.want {
				t.Fatalf("got %v", op.CancellationOnly())
			}
		})
	}
}

type cancelledDisplay struct {
	err       error
	cancelled bool
}

func (e cancelledDisplay) Error() string          { return e.err.Error() }
func (e cancelledDisplay) Unwrap() error          { return e.err }
func (e cancelledDisplay) CancellationOnly() bool { return e.cancelled }
func TestNestedCancellationReporter(t *testing.T) {
	p := captureFailure(failureMeta{}, context.Canceled, context.Canceled, roleUse)
	pure := operationOutcome{primary: &p}.operationError()
	c := captureFailure(failureMeta{stage: StageClose, annotate: true}, context.Canceled, nil, roleCleanup)
	mixed := operationOutcome{primary: &p, cleanup: []failureRecord{c}}.operationError()
	var typedNil *Error
	var nilOp *OperationError
	prepare := assembleErr("x", "kind", "id", StagePrepare, &prepareFailure{err: context.Canceled, contextErr: context.Canceled})
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"pure", pure, true}, {"cleanup", mixed, false}, {"outer join", errors.Join(pure, outcomeBusiness), false},
		{"display", cancelledDisplay{pure, true}, true}, {"failed display", cancelledDisplay{context.Canceled, false}, false},
		{"prepare", prepare, true}, {"close", assembleErr("", "", "", StageClose, context.Canceled), false},
		{"construct", assembleErr("", "", "", StageConstruct, context.Canceled), false}, {"validate", assembleErr("", "", "", StageValidate, context.Canceled), false},
		{"nil build", typedNil, false}, {"nil operation", nilOp, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := captureFailure(failureMeta{}, tc.err, context.Canceled, roleUse)
			if f.cancelled != tc.want {
				t.Fatal(f.cancelled)
			}
		})
	}
	f := captureFailure(failureMeta{}, pure, nil, roleUse)
	if f.cancelled {
		t.Fatal("inner cancellation replaced outer context")
	}
}
