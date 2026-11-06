package pluginkit

import "context"

// Preparer optionally prepares a managed instance before its graph is published.
// Construction and preparation must not mutate borrowed dependencies or perform
// irreversible external changes. Prepare must tolerate later Close on failure.
type Preparer interface{ Prepare(context.Context) error }

// Closer releases resources owned by this instance, never borrowed dependencies.
// It must stop background work before returning, tolerate partial preparation,
// and cooperate with cancellation. Managed graphs call it once per owned instance.
type Closer interface{ Close(context.Context) error }
