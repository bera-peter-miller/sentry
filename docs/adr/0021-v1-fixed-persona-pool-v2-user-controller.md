# V1 uses a fixed operator-supplied persona pool; dynamic provisioning is deferred to v2's user controller

[ADR-0015](0015-dynamic-synthetic-user-provisioning.md) decided sessions would provision brand-new synthetic personas on demand rather than draw from a fixed pool. Working through the persona-provisioning mechanics left open in `CONTEXT.md` surfaced that this doesn't hold for v1: dynamic provisioning is a write operation against the target's own account-management APIs, and building that out — plus the isolated-environment machinery it requires (ADR-0012, ADR-0016) — is more scope than v1 needs when the fixed-pool alternative ADR-0015 already considered and rejected is simpler and zero-setup.

We're superseding ADR-0015 for v1 only: [[user persona]] provisioning is a separate operator/runtime concern, not something a session's own script performs. The operator supplies a small fixed catalog of pre-built persona credentials (e.g. "admin-user", "free-tier-user", "enterprise-user") alongside the [[target environment]] base URL during onboarding — the same handoff shape as environment access (ADR-0005/0012). A session only ever selects from that catalog; Sentry never creates accounts itself in v1.

Dynamic, on-demand persona creation returns in v2 via a new [[user controller]] concept — full lifecycle management (create / reset / modify / remove), kept distinct from [[operator tooling (v2+)]] (which provisions whole environments, not individual accounts). Mint-and-discard-per-session is expected to remain the primary hot path, preserving ADR-0015's original per-session-freshness rationale; full CRUD also serves operator-facing maintenance outside that hot path. The finer mechanics (e.g. whether automatic discard and manual remove are the same primitive) are deliberately left unresolved — v2 scoping should be informed by what v1 actually ships, not designed speculatively now.

## Consequences

- `CONTEXT.md`'s **User persona** entry no longer needs a persona for every entitlement/permission combination a session might want — v1 coverage is capped at whatever the operator's fixed catalog represents. Coverage gaps here are an accepted v1 trade-off, matched by the [[validation gate]]'s existing "zero coverage for cold paths" trade-off in spirit.
- ADR-0015's own consequence — that provisioning-as-a-write-operation requires an isolated environment (ADR-0012) — no longer applies in v1, since v1 does no provisioning at all. It becomes relevant again once v2's user controller ships.
- The [[hardening lifecycle]]'s requirement of ≥2 distinct personas per session now depends on the operator's fixed pool actually containing ≥2 relevantly different persona shapes for a given target — an onboarding requirement, not a runtime one.

## Rejected

- Rewriting ADR-0015 in place — rejected in favor of superseding it, to preserve the historical record of why on-demand provisioning was the original design (the same pattern already used when ADR-0009 superseded three `api-correctness-tester` ADRs without editing them).
