// Package app provides an opt-in, single-run application entry over a managed
// plugin graph. Only the selected root's Run method is called. Dependencies are
// prepared in dependency order and closed in reverse order after Run returns.
// It does not watch configuration, update graphs, or wire contributions.
package app
