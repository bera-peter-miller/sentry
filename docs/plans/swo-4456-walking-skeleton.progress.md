# SWO-4456 — Walking skeleton: in-progress planning notes

**Status:** research done, plan NOT yet written — paused before finalizing 4 open
stack/rigor decisions with the user. Resume by re-running `/mcp__bera-skills__bera-plan`
(or just picking this back up) and working through "Open decisions" below.

## Ticket

[SWO-4456](https://beraai.atlassian.net/browse/SWO-4456) — "[sentry] Walking skeleton:
target environment → fixture session → baseline check → finding → dashboard", story
under Epic SWO-4455 ("Sentry v1"). Status: In Progress, assigned to Peter Miller.
Blocked by: none.

**Acceptance criteria** (verbatim from the Jira description):
- An operator can register a `TargetEnvironment` (base URL + auth material)
- A fixture Playwright session runs against a registered target environment
- The baseline check evaluates the run for hard failures (assertion failure, frontend
  pageerror/console error, backend 5xx/Twirp error) with no authoring or opt-in step
- A baseline-check violation emits a `Finding` with full classification
  (shape=`baseline`, tier=`structural`, service, version/build SHA, attribution refs)
- The finding appears on a minimal dashboard list view
- Finding creation is recorded as an append-only decision-log entry
  (`who`/`when`/`action`/`reason`/`prior-state`), replayable to derive current state
- A clean run (no baseline violation) produces no finding
- `who` is a stubbed identity until SWO-4457 (attribution-only auth) lands

Source draft (matches the Jira text almost verbatim, predates it):
`.scratch/sentry-v1/issues/02-walking-skeleton.md`. Epic overview with full story
sequence: `.scratch/sentry-v1/issues/01-epic-sentry-v1.md` (story order: 02 walking
skeleton → 03 auth → 04 personas → 05 session synthesis → ... → 21 feedback loops).

## Sources reviewed (all read in full via two Explore agents)

- `docs/prd/sentry-v1.md` — master v1 spec (no service/API diagram, no DB choice, no
  tech stack — explicitly disclaims existing Go code as non-authoritative prior art)
- ADRs 0001, 0004–0009, 0011–0013, 0022 in full; skimmed/read the rest (0002, 0003,
  0010, 0014–0021) — none change the walking-skeleton scope beyond what's below
- `CONTEXT.md` — domain glossary (TargetEnvironment, Session, Oracle, baseline check,
  Finding, DecisionLog, tier/shape vocab)
- `go.mod`, `main.go`, all of `cmd/*/main.go` — confirmed **zero existing Sentry code**;
  everything under `cmd/` is old "Vortex" codebase-intelligence probes (SCIP, blame,
  Jira, Confluence, Datadog), self-contained, no shared `internal/`/`pkg/` layer, no
  DB, no test files, no Makefile anywhere in the repo

## Key facts that constrain the design (with citations)

- **Seam B mapping.** PRD: "Seam B — Runtime Replay (deterministic, no LLM): input is
  a Session + a TargetEnvironment (base URL, auth, persona credentials); output is an
  OracleResult..." (PRD line 117) — SWO-4456 is "stand up Seam B plus the minimum
  orchestration shell (Finding, decision log, dashboard) end-to-end."
- **TargetEnvironment = `{baseURL, auth material}`ONLY.** No provisioning/lifecycle
  fields. Sentry is purely a client (ADR-0005, ADR-0012); "Sentry ships with no
  environment-management component" (CONTEXT.md).
- **Runtime interacts with target only via its public interface** — HTTP/GraphQL/Twirp
  endpoints + Playwright-driven UI, no source access, no privileged path (ADR-0004).
- **Zero LLM at runtime** (ADR-0006) — the whole fixture→baseline→finding path must be
  deterministic code, consistent with "no authoring or opt-in step."
- **Finding required fields** (CONTEXT.md, PRD line 103): shape, confidence tier,
  service (normally "from the Datadog span" — **no Datadog integration exists yet, so
  this needs a stand-in**, e.g. a static service name on TargetEnvironment or parsed
  from the failing request), version/build SHA (of target env at check time),
  attribution refs (invariant source / session synthesis source(s) / failing run ID —
  reduced form for a fixture session with no synthesis provenance: likely just run ID
  + fixture-session id + target-env ref).
- **Baseline check is architecturally separate from the invariant DSL** — built into
  the oracle directly, never authored, always `tier=structural`, always produces a
  finding on violation (ADR-0011, CONTEXT.md).
- **DecisionLog shape**: `{who, when, action, reason, prior-state}`, append-only,
  current state derived by replay (ADR-0007, CONTEXT.md). ADR-0008: auth is
  attribution-only forever (no RBAC) — licenses the stubbed-`who` approach; the field
  should be real/first-class now, just defaulted, not omitted.
- **No hardening lifecycle / validation gate / triage queue / finding router needed**
  for this story (ADR-0002, 0013, 0018, 0019 — all explicitly out of scope; baseline
  findings skip the validation gate entirely).
- **Rocket = Twirp backend, Launchpad = React frontend** — strongly implied (Twirp
  mentioned in baseline-check wording; React mentioned in ADR-0004's rationale for
  excluding frontend source access) but **never stated as a flat fact** in any doc —
  flagged as a to-confirm assumption, not a blocker.

## Open decisions — asked, not yet answered (user rejected the AskUserQuestion call and asked to save/pause instead)

1. **Plan rigor tier** — standard vs. deep (no `planner`/`planner-deep` subagents exist
   in this environment, so either runs inline; deep just adds a grill/risk-hardening
   pass over decisions 2–4 before the plan is finalized). *My rec: deep — foundational
   tracer-bullet story.*
2. **Backend stack** — nothing in the PRD/ADRs specifies one, and the existing Go code
   is explicitly disclaimed as non-authoritative. Options considered: **Go** (reuse
   existing module/toolchain, rename vortex→sentry, add a router — chi is already an
   indirect dep — drive Playwright via subprocess/CLI) vs. **TypeScript/Node** (native
   Playwright driver, no subprocess boundary, closer to Launchpad's presumed stack) vs.
   other. *My rec: Go, for toolchain continuity.*
3. **Storage** — no DB driver/migrations exist anywhere. Options: **Postgres**
   (durable from day one; ADR-0007 notes decision-log growth is unbounded by design)
   vs. **SQLite** (fastest to stand up, migration-later risk) vs. other. *My rec:
   Postgres.*
4. **Dashboard UI** — AC only says "minimal list view," no framework prescribed
   (distinct from Launchpad, the frontend under test). Options: **server-rendered
   HTML** (html/template, simplest) vs. **React SPA** (more setup, closer to a real
   long-term dashboard). *My rec: server-rendered HTML.*

## Resume plan

Once the user answers 1–4 above: run bera-plan's steps 3 (resolve/grill if deep),
4 (ordered step-by-step plan with stable `U1…Un` shards: Do/Files/Standards/Depends
on/Acceptance check), 5 (Mermaid flow chart), 6 (write final plan doc — this file is
scratch/progress only, the real deliverable should replace or sit alongside it, e.g.
`docs/plans/swo-4456-walking-skeleton.md`, with a `readiness:` line), 7 (report back),
8 (offer Jira hand-off — `issue_tracker_handoff` isn't configured, so this needs an
explicit ask: update SWO-4456 itself, e.g. via a comment or transition, once the plan
exists).

This file is scratch (not committed, not tracked) — safe to delete once superseded by
the final plan document.
