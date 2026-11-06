# Runtime Rebuild Implementation Plan

**Goal:** Provide whole-configuration and specified-instance updates by rebuilding affected nodes and their consumers, with no in-place replacement protocol.

**Architecture:** Runtime[T] owns one current root graph. Use pins it under an RWMutex; update stages independent new objects while reusing unaffected records, drains current Use calls, publishes once and cleans retired records. A separate operation mutex serializes staging/publication/cleanup and Close. Existing Build/BuildInto remain unchanged.

**Tech Stack:** Go, existing dependency planner, reflection for config and type validation, standard synchronization and testing.

## Approved revision

The user selected rebuild only on 2026-11-06. The earlier optional Replaceable/Ref design is superseded and removed, including its example and tests. The host must access roots through Use; plugin objects are not stable across updates. Whole and specified updates share the same staging/publishing path.

## Tasks

1. Write regression tests for transitive reconstruction, unaffected dependency reuse, structural changes, failed staging, effective typed config comparison and scope draining. Verify they fail against the old API.
2. Implement generic Open/Runtime.Use/Update/UpdateInstance/Close, candidate ownership cleanup and graph publication. Keep lifecycle protocols only.
3. Cover cancellation, cleanup failure after commit, parallel updates, startup failure, aliases, cross-kind implementations and resource close ordering.
4. Replace example/docs with rebuild-only usage. Explain lifecycle restrictions, hidden dependencies, lost object identity, stream scopes and external side effects.
5. Review changes and run full tests, race detector, vet and example.

## Important decisions

- Only root-reachable nodes are instantiated. Whole config includes inactive definitions; specified target must be active.
- Type/defaulted config snapshots use DeepEqual, preserving nil vs empty collections. Input JSON snapshots use UseNumber.
- Candidate records are newly owned; reused records are never cleaned up on staging failure or old-graph retirement.
- Only complete graphs publish. Committed distinguishes publication from cleanup failure. No automatic state migration or rollback of external effects.
- Explicit dependencies can change, with consumers rebuilt. Omitted deps on a specified update retain bindings.
- No raw Result/current-root getter, no Replace/Ref, and no implicit post-build wiring replay.

## API simplification

- Runtime.Close() has no unused context argument; plugin Closer.Close(ctx) retains its cleanup deadline.
- UpdateReport.Changes contains only ID/Action plan entries. Failure identifies one staging error separately, and CleanupErrors lists cleanup errors using the same InstanceError record.
- Failed/NotExecuted execution states and per-entry error mutation have been removed. Committed remains the sole publication indicator.
