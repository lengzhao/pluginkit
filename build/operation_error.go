package build

import (
	"fmt"
	"strings"
)

// OperationError is a completed WithRoot or WithInstance failure. It records the primary cause
// and cleanup failures independently; later context cancellation cannot change
// its cancellation classification. Use errors.Is/As to inspect original causes.
type OperationError struct{ outcome operationOutcome }

// PrimaryError returns the annotated primary failure, or nil for cleanup-only failure.
func (e *OperationError) PrimaryError() error {
	if e == nil || e.outcome.primary == nil {
		return nil
	}
	return e.outcome.primary.diagnosticError()
}

// CleanupErrors returns a detached list with StageClose, ID and kind annotations.
func (e *OperationError) CleanupErrors() []InstanceError {
	if e == nil || len(e.outcome.cleanup) == 0 {
		return nil
	}
	out := make([]InstanceError, 0, len(e.outcome.cleanup))
	for _, f := range e.outcome.cleanup {
		out = append(out, InstanceError{ID: f.meta.id, Err: f.diagnosticError()})
	}
	return out
}

// CancellationOnly reports cooperative context.Canceled at the failure boundary
// with no cleanup failure. It does not treat deadlines as graceful signal exits.
func (e *OperationError) CancellationOnly() bool {
	return e != nil && e.outcome.primary != nil && e.outcome.primary.cancelled && len(e.outcome.cleanup) == 0
}

// Unwrap exposes each logical failure once, primary before cleanup failures.
func (e *OperationError) Unwrap() []error {
	if e == nil {
		return nil
	}
	out := make([]error, 0, 1+len(e.outcome.cleanup))
	if primary := e.PrimaryError(); primary != nil {
		out = append(out, primary)
	}
	for _, f := range e.outcome.cleanup {
		out = append(out, f.diagnosticError())
	}
	return out
}
func (e *OperationError) Error() string {
	if e == nil {
		return ""
	}
	var messages []string
	for _, err := range e.Unwrap() {
		messages = append(messages, fmt.Sprint(err))
	}
	if len(messages) == 0 {
		return "pluginkit operation failed"
	}
	return strings.Join(messages, "\n")
}
