package build

import (
	"context"
	"errors"
)

type failureRole uint8

const (
	roleOrdinary failureRole = iota
	roleContext
	rolePrepare
	roleUse
	roleCleanup
)

type failureMeta struct {
	stage          Stage
	field, id, use string
	annotate       bool
}
type failureRecord struct {
	meta              failureMeta
	cause, contextErr error
	cancelled         bool
}

func captureFailure(meta failureMeta, cause, contextErr error, role failureRole) failureRecord {
	f := failureRecord{meta: meta, cause: cause, contextErr: contextErr}
	f.cancelled = (role == roleContext || role == rolePrepare || role == roleUse) && contextErr == context.Canceled && cancellationCause(cause)
	return f
}

// Inspect only the returned cause at the failure boundary. Framework outcomes
// already carry a decision; legacy stage knowledge stays inside build.
func cancellationCause(err error) bool {
	if err == nil {
		return false
	}
	if reporter, ok := err.(interface{ CancellationOnly() bool }); ok {
		return reporter.CancellationOnly()
	}
	if e, ok := err.(*Error); ok {
		if e == nil || e.Stage != StagePrepare || e.ContextError() != context.Canceled {
			return false
		}
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		found := false
		for _, e := range multi.Unwrap() {
			if e == nil {
				continue
			}
			found = true
			if !cancellationCause(e) {
				return false
			}
		}
		return found
	}
	if single, ok := err.(interface{ Unwrap() error }); ok {
		return cancellationCause(single.Unwrap())
	}
	return err == context.Canceled
}
func (f failureRecord) legacyError() error {
	if !f.meta.annotate {
		return f.cause
	}
	cause := f.cause
	if f.meta.stage == StagePrepare {
		cause = &prepareFailure{err: cause, contextErr: f.contextErr}
	}
	return assembleErr(f.meta.field, f.meta.use, f.meta.id, f.meta.stage, cause)
}
func (f failureRecord) diagnosticError() error {
	if f.meta.annotate {
		return f.legacyError()
	}
	if e, ok := f.cause.(*Error); ok && e != nil {
		return e
	}
	if f.meta.stage != "" {
		return assembleErr(f.meta.field, f.meta.use, f.meta.id, f.meta.stage, f.cause)
	}
	return f.cause
}

type operationOutcome struct {
	primary *failureRecord
	cleanup []failureRecord
}

func (o operationOutcome) legacyError() error {
	if len(o.cleanup) == 0 {
		if o.primary == nil {
			return nil
		}
		return o.primary.legacyError()
	}
	errs := make([]error, 0, 1+len(o.cleanup))
	if o.primary != nil {
		errs = append(errs, o.primary.legacyError())
	}
	for _, f := range o.cleanup {
		errs = append(errs, f.legacyError())
	}
	return errors.Join(errs...)
}
func (o operationOutcome) operationError() error {
	if o.primary == nil && len(o.cleanup) == 0 {
		return nil
	}
	return &OperationError{outcome: o}
}
