# PluginKit startup simplification

Approved for implementation by the user, in the order discussed.

## Approaches
Use local simplification and deletion. Do not add a cross-repository framework or merge lifecycle/terminal policies with different semantics.

## Scope and constraints
- Share private load/execute steps with lazy default graph. Preserve cancellation before IO, nil graph diagnostics and distinct host policies.

Except the confirmed AgentKit case-alias override bug, preserve commands, config, error causes/phases, Result identity, signal ownership, Stop budgets and cleanup ordering. No public kernel/root/cap changes, replace directives, releases, merges, deployments or service operations. Independent branch review and separate PR per repository.
