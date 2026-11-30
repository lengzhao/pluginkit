# Build Preparation Optimization Implementation Plan

> **For agentic workers:** Use executing-plans and test-driven-development; implement sequentially in this isolated worktree. The user approved these scoped optimizations and requested a new PR after verification.

**Goal:** Remove repeated managed config preparation and app root re-parsing, and improve safe parse diagnostics without changing accepted configurations, lifecycle ordering, cancellation or error chains.
**Architecture:** Managed plans retain the prepared constructor argument plus an independent comparison snapshot. Existing Build remains unchanged. Runtime exposes root ID/kind without an object reference. Safe parse diagnostics contain fixed categories and numeric locations; underlying errors remain available via Unwrap.
**Spec:** User-approved scope in this conversation; lifecycle core and error outcome model are explicitly deferred.

## Constraints and review focus

Preserve pointer/value config behavior, constructor-visible defaults (including private fields), snapshot isolation for maps/slices/pointers, nil/empty distinctions, large integers and runtime update decisions. Hooks are already required to be pure/deterministic; supported managed configs now run them once per plan. Uncopyable private references retain the existing second-preparation fallback. Do not add an unsafe/general-purpose clone library. Preserve root ID/kind across kind updates without exposing objects. Never display configuration values/keys through parse diagnostics; preserve errors.Is/As. Keep all signal, cleanup, JSON/YAML acceptance and exit-code behavior.

## Task 1: Prepared config reuse

- [x] Add failing tests in build/runtime_test.go for one decode/default/validate per supported config, constructor mutation isolation and no-op update equality, pointer/value/defaulted private fields.
- [x] Add a private snapshot copier in build/decode.go (typed values, exported nested fields; unsupported private mutable references fall back). Managed node retains prepared argument; construct reuses it; preflight stores independent snapshot. Existing Build still prepares during construction.
- [x] Run build tests and complete suite; commit scoped change.

## Task 2: Root metadata

- [x] Add failing build/app tests for Runtime.RootInfo() (id,kind), current-kind updates and root diagnostics when constructors mutate the original input graph.
- [x] Implement read-locked metadata access from the active plan; after Close return root ID and empty kind. Replace app's config.Parse with metadata access. Retain errors.Is/As and existing execution/cancellation paths.
- [x] Run build/app tests; commit scoped change.

## Task 3: Safe parse diagnostics

- [x] Add failing tests for safe duplicate/non-string/extra-document/shape/decode/syntax diagnostic categories and numeric locations where available, with sample values absent and original causes retained.
- [x] Add a private structured parse diagnostic; known validation paths supply fixed categories and node positions. yaml/json library failures receive a fixed category and safe numeric position if reliably available; never parse or display arbitrary library error text. Keep decoder format selection and acceptance unchanged.
- [x] Run app tests; update relevant README explanation and run full test/race/vet, example and diff checks.

## Delivery

Create a separate PR against main after validation. Only describe this diff; exclude lifecycle-core refactoring, error outcome redesign, JSON scanner changes and inherited PR #2 changes. Preserve the existing branch and worktree. Report unsupported cases and platform validation limits accurately.


## Execution and review results

Implemented sequentially on `codex/pluginkit-prepared-config`, based on merged PR #2 / main `457d42e`. Lifecycle core, outcome model, signal handling and JSON format-selection behavior are unchanged.

Independent review found four Important issues; all were reproduced RED→GREEN: named pointer dynamic type must be retained, prepared constructor arguments must be released from persistent plans (including reused nodes), container size must be checked before allocation, and NaN-bearing shared references must retain legacy DeepEqual identity behavior. A reported incorrect root location was also reproduced and corrected for leading JSON whitespace and YAML document markers. No Critical findings or declined-to-judge items. Fix verification was by regression tests and whole-suite execution, without a second review dispatch.

Fallback is deliberately conservative: private mutable references, opaque/NaN values, map keys whose identity cannot be copied, and deep/large/cyclic configs retain the legacy independent preparation. The 64-depth / 1024-value traversal budget is internal and does not reject configurations. Prepared arguments are staging-only and are cleared on every stage exit.

Verified on macOS arm64 / Go 1.26.1:

- `go test ./... -count=1`: PASS.
- `go test -race ./... -count=1`: PASS.
- `go vet ./...`, `git diff --check`: PASS.
- Main example and --help: PASS.
- Same benchmark file on baseline main and optimized tree, `go test ./build -run '^$' -bench '^BenchmarkManagedConfigPreparation$' -benchmem -count=3`: flat 95 → 74 allocs/op, about 7347 → 5333 B/op; nested 202 → 161 allocs/op, about 11133 → 8631 B/op. These are local microbenchmarks for two fixtures, not a general speed guarantee.

YAML syntax/value errors without reliable structured locations show file/category only; no guessed position or upstream message is displayed. Original causes remain directly available through Unwrap. Non-Unix behavior was not run on a real target platform.
