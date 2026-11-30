//go:build unix

package app

import (
	"context"
	"os"
	"syscall"
)

func notifyTermination(ctx context.Context) (context.Context, func(), func() bool) {
	return notifySignals(ctx, os.Interrupt, syscall.SIGTERM)
}
