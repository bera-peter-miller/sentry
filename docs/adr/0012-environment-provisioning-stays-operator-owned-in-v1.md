# Sentry does not provision its own target environments in v1, even for sessions that need writes

Folding in the launchpad/rocket harness surfaced a real gap: some sessions need a freshly-provisioned, isolated environment to run safely (e.g. dynamically-provisioned synthetic users, which mutate state via write RPCs and can't touch live DEV). The harness's own design (its ADR-0002–0004) had Sentry-equivalent logic provision a per-app-scoped local stack itself. Adopting that wholesale would mean the runtime absorbing environment ownership, directly reversing the original v2 design's stance (ADR-0005: Sentry is a client of an operator-provided [[target environment]], never a provisioner).

We're keeping ADR-0005 exactly as written for v1: a human operator provisions the environment ahead of time, for every session, no exceptions. Self-provisioning (an operator-tooling layer that spins up a scoped, disposable stack on the runtime's behalf, then hands it a base URL like any other operator would) is real and wanted, but explicitly deferred to v2 rather than folded in now — it's additive scope that sits beside [[session synthesis]], not a change to the runtime's contract, so deferring it costs nothing today.

## Consequences

- v1 sessions requiring write-safe isolation (synthetic user provisioning, etc.) are blocked on a human setting up that environment first — a real limitation on how much of the launchpad/rocket harness's original ambition ships in v1.
- The eventual v2 "operator tooling" layer must preserve the [[target environment]] contract unchanged (a base URL + auth material) — the runtime should never be able to tell a self-provisioned environment from a human-provisioned one.

## Rejected

- Runtime-owned provisioning (the harness's original design, applied directly) — rejected for v1 specifically to avoid reversing ADR-0005 under time pressure; revisit once there's a real self-provisioning design, not as a byproduct of merging the two ADR sets.
