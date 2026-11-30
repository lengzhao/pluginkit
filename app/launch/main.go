package launch

import (
	"context"
	"errors"

	"github.com/lengzhao/pluginkit"
	"github.com/lengzhao/pluginkit/build"
)

// InvocationReceiver optionally binds borrowed host ports to a fresh main root.
// Binding happens after Prepare and immediately before Run. Constructors and
// Prepare must not depend on these ports. Receivers must release retained port
// references when Run completes, never close them or reuse the root concurrently.
type InvocationReceiver interface{ SetInvocation(Invocation) }

// RunMain constructs a real Runnable root graph, binds its invocation if supported,
// runs it once, then closes the graph. Empty rootID means "main". It owns no
// process policy: no signals, printing, registration or exit-code classification.
// It preserves WithRoot's OperationError, cancellation and panic contracts. Nil ctx
// is rejected, matching Execute; arguments are copied and nil streams normalized.
func RunMain(ctx context.Context, graph map[string]any, rootID string, call Invocation) error {
	if ctx == nil {
		return errors.New("pluginkit launch: nil context")
	}
	if rootID == "" {
		rootID = "main"
	}
	call = normalizeInvocation(call)
	return build.WithRoot[pluginkit.Runnable](ctx, graph, rootID, func(scope context.Context, root pluginkit.Runnable) error {
		if receiver, ok := root.(InvocationReceiver); ok {
			receiver.SetInvocation(call)
		}
		return root.Run(scope)
	})
}
