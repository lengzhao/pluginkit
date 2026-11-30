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
	annotated         error
	diagnostic        error
}

func captureFailure(meta failureMeta, cause, contextErr error, role failureRole) failureRecord {
	f := failureRecord{meta: meta, cause: cause, contextErr: contextErr}
	f.cancelled = (role == roleContext || role == rolePrepare || role == roleUse) && contextErr == context.Canceled && cancellationCause(cause)
	if meta.annotate {
		wrapped := cause
		if meta.stage == StagePrepare {
			wrapped = &prepareFailure{err: cause, contextErr: contextErr}
		}
		f.annotated = assembleErr(meta.field, meta.use, meta.id, meta.stage, wrapped)
	}
	f.diagnostic = f.legacyError()
	if !meta.annotate && meta.stage != "" {
		if detail, ok := cause.(*Error); !ok || detail == nil {
			f.diagnostic = assembleErr(meta.field, meta.use, meta.id, meta.stage, cause)
		}
	}
	return f
}

// Inspect only the returned cause at the failure boundary. Framework outcomes
// already carry a decision; legacy stage knowledge stays inside build.
func cancellationCause(err error) bool {
	if isNil(err) {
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

// The annotation is a cached view derived once from the facts, so legacy
// UpdateReport.Failure.Err remains the same error exposed by the returned chain.
func (f failureRecord) legacyError() error {
	if f.annotated != nil {
		return f.annotated
	}
	return f.cause
}
func (f failureRecord) diagnosticError() error { return f.diagnostic }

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
