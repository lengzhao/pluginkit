# Build Preparation Optimization Implementation Plan

> **For agentic workers:** Use executing-plans and test-driven-development; implement sequentially in this isolated worktree. The user approved these scoped optimizations and requested a new PR after verification.

**Goal:** Remove repeated managed config preparation and app root re-parsing, and improve safe parse diagnostics without changing accepted configurations, lifecycle ordering, cancellation or error chains.
**Architecture:** Managed plans retain the prepared constructor argument plus an independent comparison snapshot. Existing Build remains unchanged. Runtime exposes root ID/kind without an object reference. Safe parse diagnostics contain fixed categories and numeric locations; underlying errors remain available via Unwrap.
**Spec:** User-approved scope in this conversation; lifecycle core and error outcome model are explicitly deferred.

## Constraints and review focus

Preserve pointer/value config behavior, constructor-visible defaults (including private fields), snapshot isolation for maps/slices/pointers, nil/empty distinctions, large integers and runtime update decisions. Hooks are already required to be pure/deterministic; supported managed configs now run them once per plan. Uncopyable private references retain the existing second-preparation fallback. Do not add an unsafe/general-purpose clone library. Preserve root ID/kind across kind updates without exposing objects. Never display configuration values/keys through parse diagnostics; preserve errors.Is/As. Keep all signal, cleanup, JSON/YAML acceptance and exit-code behavior.

## Task 1: Prepared config reuse

- [ ] Add failing tests in build/runtime_test.go for one decode/default/validate per supported config, constructor mutation isolation and no-op update equality, pointer/value/defaulted private fields.
- [ ] Add a private snapshot copier in build/decode.go (typed values, exported nested fields; unsupported private mutable references fall back). Managed node retains prepared argument; construct reuses it; preflight stores independent snapshot. Existing Build still prepares during construction.
- [ ] Run build tests and complete suite; commit scoped change.

## Task 2: Root metadata

- [ ] Add failing build/app tests for Runtime.RootInfo() (id,kind), current-kind updates and root diagnostics when constructors mutate the original input graph.
- [ ] Implement read-locked metadata access from the active plan; after Close return root ID and empty kind. Replace app's config.Parse with metadata access. Retain errors.Is/As and existing execution/cancellation paths.
- [ ] Run build/app tests; commit scoped change.

## Task 3: Safe parse diagnostics

- [ ] Add failing tests for safe duplicate/non-string/extra-document/shape/decode/syntax diagnostic categories and numeric locations where available, with sample values absent and original causes retained.
- [ ] Add a private structured parse diagnostic; known validation paths supply fixed categories and node positions. yaml/json library failures receive a fixed category and safe numeric position if reliably available; never parse or display arbitrary library error text. Keep decoder format selection and acceptance unchanged.
- [ ] Run app tests; update relevant README explanation and run full test/race/vet, example and diff checks.

## Delivery

Create a separate PR against main after validation. Only describe this diff; exclude lifecycle-core refactoring, error outcome redesign, JSON scanner changes and inherited PR #2 changes. Preserve the existing branch and worktree. Report unsupported cases and platform validation limits accurately.
