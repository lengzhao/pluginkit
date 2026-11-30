package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lengzhao/pluginkit/app/configio"
)

// Catch adapters that expose raw parser values or change the existing cause chain.
func TestRunFileParseAdaptationBoundary(t *testing.T) {
	err := RunFile(context.Background(), writeConfig(t, "main: {use: x, config: {secret: !!int PRIVATE_VALUE}}"), Options{})
	if err == nil || strings.Contains(err.Error(), "PRIVATE_VALUE") || !strings.HasPrefix(err.Error(), "pluginkit app parse: file=") {
		t.Fatalf("unsafe/changed display: %v", err)
	}
	cause := errors.Unwrap(err)
	if cause == nil || !errors.Is(err, cause) || !strings.Contains(cause.Error(), "PRIVATE_VALUE") {
		t.Fatalf("changed parser cause: %v", err)
	}
	var parsed *configio.ParseError
	if errors.As(err, &parsed) {
		t.Fatal("RunFile historically unwraps directly to parser cause")
	}
	var phase *phaseError
	if !errors.As(err, &phase) || phase.CancellationOnly() {
		t.Fatal("parse became operation cancellation")
	}
}
