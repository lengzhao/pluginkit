package app

import (
	"context"
	"fmt"

	"github.com/lengzhao/pluginkit/build"
)

type phaseError struct {
	phase      string
	err        error
	contextErr error
	id         string
	use        string
	diagnostic *parseDiagnostic
}

func (e *phaseError) Error() string {
	if e.phase == "parse" {
		if e.diagnostic != nil {
			return "pluginkit app parse: " + e.diagnostic.Error()
		}
		return "pluginkit app parse: invalid configuration; expected one object document with unique string keys"
	}
	if e.id != "" {
		return fmt.Sprintf("pluginkit app %s: id=%q use=%q: %v", e.phase, e.id, e.use, e.err)
	}
	return fmt.Sprintf("pluginkit app %s: %v", e.phase, e.err)
}
func (e *phaseError) Unwrap() error { return e.err }

// Inspect every branch: errors.Is alone would hide business/cleanup errors in
// an errors.Join that also contains cancellation. Cleanup is always a failure.
func onlyCancellation(err error) bool {
	if err == nil {
		return false
	}
	if e, ok := err.(*phaseError); ok {
		if e == nil || (e.phase != "open" && e.phase != "run") || (e.phase == "run" && e.contextErr != context.Canceled) {
			return false
		}
	}
	if e, ok := err.(*build.Error); ok {
		if e == nil || e.Stage != build.StagePrepare || e.ContextError() != context.Canceled {
			return false
		}
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		found := false
		for _, child := range multi.Unwrap() {
			if child == nil {
				continue
			}
			found = true
			if !onlyCancellation(child) {
				return false
			}
		}
		return found
	}
	if single, ok := err.(interface{ Unwrap() error }); ok {
		return onlyCancellation(single.Unwrap())
	}
	return err == context.Canceled
}
