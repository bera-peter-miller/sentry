# Sentry subsumes the agent-driven launchpad/rocket test harness; its old codename "sentry" is retired

A companion effort (design-grilled separately, in `api-correctness-tester`, under the working codename `sentry`) designed a standalone agent-driven Playwright test harness for launchpad/rocket: dynamic synthetic users, local testcontainers isolation, frontend↔backend coverage mapping, a scenario hardening lifecycle, and human-gated Jira filing. *(Naming note, added when this project was later renamed from "Vortex" to "Sentry" — see [ADR-0022](0022-project-renamed-vortex-to-sentry.md): the harness's discarded codename below and this project's current name are spelled identically but are otherwise unrelated. This ADR predates the rename and describes the project by its name at the time, "vortex," throughout — replaced with "Sentry" here for consistency with the rest of the ADR set, while the harness's dead codename `sentry` is left as originally written, in backticks, to mark it as a name, not this project.)*

Its own ADRs (0009, 0013, 0015, 0016) concluded — correctly, given Sentry-as-it-existed-then (five read-only CLI probes, no execution surface) — that Sentry was the wrong shape to host this harness, and treated Sentry as an external tool the harness would merely shell out to for root-cause enrichment.

Sentry v2 changes that premise: it's now a session-replay regression-testing runtime with its own target-environment abstraction, exactly the execution substrate the harness needs. We're folding the harness into Sentry rather than building it a second time as a separate product: the harness's scenarios become Sentry [[session]]s, its hardening lifecycle becomes an application of the [[validation gate]] pattern, its triage queue and Jira-drafting become a [[finding router]] action. There is no separate `sentry` going forward — the launchpad/rocket harness is simply Sentry's first real [[target system]].

## Consequences

- Supersedes `api-correctness-tester`'s ADR-0009 ("standalone harness repo"), ADR-0013 ("Sentry stays a separate intelligence tool"), ADR-0015 (CLI-shelling for enrichment), and ADR-0016 (Sentry-only automatic enrichment) — their premise no longer holds. That repo's ADRs aren't edited as part of this change; raising a follow-up note/issue there is a separate, human-driven step.
- `api-correctness-tester`'s other harness ADRs (0001–0008, 0011, 0012, 0014) describe Playwright authoring, coverage mapping, and Jira-drafting mechanics that remain valid — they get adopted into Sentry's own ADR set rather than restated from scratch.
- Sentry's own README/positioning (five joined codebase-intelligence probes) is now fully superseded by the v2 pivot this decision completes; the probes become inference-time tooling rather than the product itself (already recorded in the original v2 ADR set, ADR-0001–0008).

## Rejected

- Keeping the harness (codename `sentry`) as a separate repo that calls Sentry's CLI for enrichment only (the original plan) — became untenable once Sentry's own scope grew to include exactly the session/replay/environment machinery the harness needed; maintaining two parallel runtimes for the same underlying problem isn't a real alternative once the overlap is this large.
