# 01 — Epic: Sentry v1

**What to build:** Sentry — a self-hosted, session-based regression-testing platform for the Rocket (backend) + Launchpad (frontend) pair. Given a target system, Sentry synthesizes realistic multi-operation sessions (Playwright scripts an agent authors from observed traffic, a data-catalog crawl, and a site crawl) and replays them against an operator-provided target environment. The oracle — an always-on baseline check plus a set of adopted invariants — catches behavioral/logic, UX, and cross-service/integration regressions, plus hard errors, that per-endpoint tests miss.

Hard architectural split: **inference time** is agentic (an LLM authors sessions and proposes candidate invariants); **runtime** is deterministic replay only, no LLM call ever executes during a test run. Nothing reaches production trust on an LLM's say-so alone — every non-schema invariant clears a validation gate against real traffic before it's adopted, and every session hardens through repeated clean runs across personas before its failures reach anyone. Every state change is an append-only, reversible decision-log entry.

Full spec: `docs/prd/sentry-v1.md` (tracked as [bera-peter-miller/sentry#2](https://github.com/bera-peter-miller/sentry/issues/2)). Domain vocabulary: `CONTEXT.md`. Architectural decisions: `docs/adr/`.

**Status:** ready-for-agent (epic — decompose via the stories below rather than implementing directly)

## Stories (dependency order)

- [ ] 02 — Walking skeleton: target environment → fixture session → baseline check → finding → dashboard
- [ ] 03 — Attribution-only authentication
- [ ] 04 — Fixed persona pool & multi-persona session runs
- [ ] 05 — Session synthesis v1: site crawl → topology → agent-authored session
- [ ] 06 — Observed-traffic synthesis source
- [ ] 07 — Data-catalog synthesis source
- [ ] 08 — Invariant DSL + deterministic checker
- [ ] 09 — Invariant proposal: schema & observed tiers
- [ ] 10 — Invariant proposal: code-derived & bug-derived tiers
- [ ] 11 — Validation gate
- [ ] 12 — Triage queue Artifact
- [ ] 13 — Refinement flow
- [ ] 14 — Consistency invariant mechanics
- [ ] 15 — Hardening lifecycle & quarantine
- [ ] 16 — Finding grouping by root-cause key
- [ ] 17 — Finding router & shadow mode
- [ ] 18 — Draft-ticket router action
- [ ] 19 — Decision log full coverage & reversal
- [ ] 20 — Governance surface dashboard
- [ ] 21 — Feedback loop mechanisms
