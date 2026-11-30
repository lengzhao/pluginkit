package app

import (
	"fmt"
	"github.com/lengzhao/pluginkit/app/configio"
	"strings"

	"github.com/lengzhao/pluginkit/build"
)

type phaseError struct {
	phase      string
	err        error
	id, use    string
	diagnostic *configio.ParseError
}

func (e *phaseError) Error() string {
	if e.phase == "parse" {
		if e.diagnostic != nil {
			return "pluginkit app parse: " + e.diagnostic.Error()
		}
		return "pluginkit app parse: invalid configuration; expected one object document with unique string keys"
	}
	if op := outerOperation(e); op != nil {
		var parts []string
		if primary := op.PrimaryError(); primary != nil {
			parts = append(parts, operationFailureMessage(primary, "open"))
		}
		for _, cleanup := range op.CleanupErrors() {
			parts = append(parts, operationFailureMessage(cleanup.Err, "close"))
		}
		return strings.Join(parts, "\n")
	}
	return phaseMessage(e.phase, e.id, e.use, e.err)
}
func (e *phaseError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// CancellationOnly forwards only our directly wrapped operation's frozen
// decision. Parse/load/argument errors never become graceful cancellation.
func (e *phaseError) CancellationOnly() bool {
	op := outerOperation(e)
	return op != nil && op.CancellationOnly()
}
func outerOperation(err error) *build.OperationError {
	if op, ok := err.(*build.OperationError); ok {
		return op
	}
	if e, ok := err.(*phaseError); ok && e != nil {
		switch e.phase {
		case "operation", "open", "run", "close":
			op, _ := e.err.(*build.OperationError)
			return op
		}
	}
	return nil
}
func operationFailureMessage(err error, phase string) string {
	if detail, ok := err.(*build.Error); ok && detail != nil {
		if detail.Stage == build.StageUse {
			phase = "run"
		}
		return fmt.Sprintf("pluginkit app %s: stage=%s id=%q use=%q: %v", phase, detail.Stage, detail.ID, detail.Use, detail.Err)
	}
	return phaseMessage(phase, "", "", err)
}
func phaseMessage(phase, id, use string, err error) string {
	if id != "" {
		return fmt.Sprintf("pluginkit app %s: id=%q use=%q: %v", phase, id, use, err)
	}
	return fmt.Sprintf("pluginkit app %s: %v", phase, err)
}
