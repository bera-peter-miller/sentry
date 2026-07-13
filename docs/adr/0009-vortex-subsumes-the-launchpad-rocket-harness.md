# Vortex subsumes the agent-driven launchpad/rocket test harness; there is no separate "sentry"

A companion effort (design-grilled separately, in `api-correctness-tester`, under the working name `sentry`) designed a standalone agent-driven Playwright test harness for launchpad/rocket: dynamic synthetic users, local testcontainers isolation, frontend↔backend coverage mapping, a scenario hardening lifecycle, and human-gated Jira filing. Its own ADRs (0009, 0013, 0015, 0016) concluded — correctly, given vortex-as-it-existed-then (five read-only CLI probes, no execution surface) — that vortex was the wrong shape to host this harness, and treated vortex as an external tool the harness would merely shell out to for root-cause enrichment.

Vortex v2 changes that premise: it's now a session-replay regression-testing runtime with its own target-environment abstraction, exactly the execution substrate the harness needs. We're folding the harness into vortex rather than building it a second time as a separate product: sentry's scenarios become vortex [[session]]s, its hardening lifecycle becomes an application of the [[validation gate]] pattern, its triage queue and Jira-drafting become a [[finding router]] action. There is no separate "sentry" going forward — the launchpad/rocket harness is simply vortex's first real [[target system]].

## Consequences

- Supersedes `api-correctness-tester`'s ADR-0009 ("standalone harness repo"), ADR-0013 ("vortex stays a separate intelligence tool"), ADR-0015 (CLI-shelling for enrichment), and ADR-0016 (vortex-only automatic enrichment) — their premise no longer holds. That repo's ADRs aren't edited as part of this change; raising a follow-up note/issue there is a separate, human-driven step.
- `api-correctness-tester`'s other harness ADRs (0001–0008, 0011, 0012, 0014) describe Playwright authoring, coverage mapping, and Jira-drafting mechanics that remain valid — they get adopted into vortex's own ADR set rather than restated from scratch.
- Vortex's own README/positioning (five joined codebase-intelligence probes) is now fully superseded by the v2 pivot this decision completes; the probes become inference-time tooling rather than the product itself (already recorded in the original v2 ADR set, ADR-0001–0008).

## Rejected

- Keeping sentry as a separate repo that calls vortex's CLI for enrichment only (the original plan) — became untenable once vortex's own scope grew to include exactly the session/replay/environment machinery sentry needed; maintaining two parallel runtimes for the same underlying problem isn't a real alternative once the overlap is this large.
