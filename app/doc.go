// Package app provides an opt-in, single-run application entry over a managed
// plugin graph. Only the selected root's Run method is called. Dependencies are
// prepared in dependency order and closed in reverse order after Run returns.
// It uses build.WithRoot; errors expose the completed build.OperationError
// through errors.As. CLI cancellation decisions use that outer operation only.
// Main executes a default CLI bootstrap graph, or a graph explicitly supplied
// by a leading --bootstrap option. Startup commands and read-only sources use
// the neutral app/launch protocols. Only Main registers the standard preset;
// importing app or calling Run/RunFile does not register startup kinds.
// The optional app/plugins/manager package must be explicitly imported and
// configured in the command list. Main owns process exit; the zero-profile host
// owns signals. An explicit HostProfile can delegate signal and argument policy
// to application startup plugins. launch.RunMain binds borrowed Invocation ports
// to a real Runnable root graph through the optional InvocationReceiver.
// It does not watch configuration, update graphs, or wire contributions.
package app
