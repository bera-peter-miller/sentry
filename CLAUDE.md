## Project

**Sentry** is a self-hosted, session-based regression-testing platform for the Rocket (backend) + Launchpad (frontend) pair. Given a target system, it synthesizes realistic multi-operation sessions (Playwright scripts an agent authors from observed traffic, a data-catalog crawl, and a site crawl) and replays them against an operator-provided target environment. The oracle — an always-on baseline check plus a set of adopted invariants — catches the regression classes isolated per-endpoint tests miss: behavioral/logic, UX, and cross-service/integration regressions, alongside hard errors (5xx, panics, console errors).

The architecture has a hard split: **inference time** is agentic (an LLM authors sessions and proposes candidate invariants) and **runtime** is deterministic replay only — no LLM call ever executes during a test run. Nothing reaches production trust on an LLM's say-so alone: every non-schema invariant must clear a validation gate (≥500 real traffic records — clean passes adopt, all-fail discards, mixed goes to a human via the triage queue) and every session must harden through repeated clean runs across personas before its failures reach the finding router. Every state change is an append-only, reversible decision-log entry.

Full v1 spec: `docs/prd/sentry-v1.md` (tracked as [bera-peter-miller/sentry#2](https://github.com/bera-peter-miller/sentry/issues/2)). Domain vocabulary: `CONTEXT.md`. Architectural decisions: `docs/adr/`.

## Agent skills

### Issue tracker

Issues live as GitHub issues on the fork `bera-peter-miller/sentry` (not `origin`/`bera-jamal-cole/vortex`). See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-label vocabulary (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`), names unchanged. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
