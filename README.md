# Sentry

**A self-hosted, session-based regression-testing platform for the Rocket (backend) + Launchpad (frontend) pair.**

Given a target system, Sentry synthesizes realistic multi-operation *sessions* — Playwright scripts an agent authors from observed traffic, a data-catalog crawl, and a site crawl — and replays them against an operator-provided target environment. An oracle (an always-on baseline check plus a set of adopted invariants) catches the regression classes isolated per-endpoint tests miss: behavioral/logic, UX, and cross-service/integration regressions, alongside hard errors (5xx, panics, console errors).

---

## The problem

Analysis of 100 recently-resolved bugs across SWO and BOOM shows the dominant failure classes only manifest across a multi-operation, state-mutating sequence — not a single request:

- **Behavioral / logic regressions** — the response is well-formed but semantically wrong (e.g. `SearchAudiences` returning archived audiences, SWO-3811). Existing assertions can't anticipate the novel input that trips this.
- **UX regressions** — a UI workflow silently breaks (stuck dialog, wrong modal state, a "No Data" hang) with nothing crashing (SWO-3651), common in the Launchpad frontend.
- **Cross-service / integration regressions** — a change in one service breaks a downstream consumer that wasn't in the same PR (the Node-Graph → Go migration fallout: SWO-3694, SWO-3727/28).
- **Hard errors** (5xx, panics, console errors) also slip through in practice.

Hand-written per-endpoint tests can't anticipate the input shapes that actually break things, and LLM-as-judge "AI QA" tools carry an unbounded false-positive rate. There's also an organizational constraint: any tool that ingests real customer traffic and mirror-environment data must stay inside the org's own security perimeter, ruling out a SaaS-shaped tool.

## How it works

The architecture has a hard split between two phases:

- **Inference time** (agentic, offline/on-demand) — an LLM authors session scripts and proposes candidate invariants. This is where all "AI" behavior lives.
- **Runtime** (deterministic, replay-only) — a session executes against the target and gets checked against an always-on baseline check plus a set of *adopted* invariants. No LLM runs at test-execution time.

Nothing gets adopted into the automated oracle on an LLM's say-so alone:

- Every non-schema candidate **invariant** must be replayed against ≥500 real traffic records first (the **validation gate**). Clean pass → adopt. All violations → discard. Mixed → a human decides via the **triage queue**.
- Every newly-synthesized **session** starts in `draft` and must pass 5 consecutive clean runs across ≥2 personas before it's `trusted` (the **hardening lifecycle**) — the same "prove it's stable before it's trusted" pattern applied to the session itself.

Every state change — invariant adoption, session hardening status, a finding, a triage decision, router config — is an append-only, reversible **decision log** entry.

Full domain vocabulary (session, invariant, oracle, validation gate, hardening lifecycle, finding router, decision log, and more) lives in [`CONTEXT.md`](./CONTEXT.md) — treat it as the source of truth for terminology. The full v1 spec is [`docs/prd/sentry-v1.md`](./docs/prd/sentry-v1.md).

## What's shipped today

A walking-skeleton backend (`backend/`, Node/TypeScript) implementing the core request→oracle→finding loop end to end:

- **TargetEnvironment registration** — register a base URL + auth material to test against.
- **Run triggering** — trigger a session run against a registered target environment.
- **Baseline oracle** — the always-on hard-failure check (no authoring or opt-in required).
- **Finding** creation on a baseline violation.
- **Decision log** — every registration and run is recorded as an append-only entry. The `who` field is currently a stubbed `"system"` value — real attribution requires authentication, not yet built.
- **Findings dashboard** — a read-only `/findings` view.

See [`backend/README.md`](./backend/README.md) for prerequisites, setup, and a full walkthrough (including both the clean and regression-detected scenarios against the bundled fixture target).

## Repository layout

```
sentry/
├── backend/            # the implementation — see backend/README.md
├── CONTEXT.md           # domain glossary — source of truth for terminology
├── docs/
│   ├── adr/             # architectural decisions (0001–0022)
│   ├── prd/sentry-v1.md # full v1 PRD
│   └── agents/          # agent-facing skill docs (issue tracker, triage labels, domain docs)
└── README.md
```

`cmd/*-probe/`, `main.go`, and `go.mod` at the repo root are pre-pivot "Vortex" code (a codebase-intelligence tool) — superseded and unrelated to Sentry going forward (see [ADR-0009](./docs/adr/0009-vortex-subsumes-the-launchpad-rocket-harness.md) and [ADR-0022](./docs/adr/0022-project-renamed-vortex-to-sentry.md)).

## Documentation

| Document | What it covers |
|---|---|
| [`CONTEXT.md`](./CONTEXT.md) | Domain glossary — session, invariant, oracle, validation gate, hardening lifecycle, finding router, decision log, and more. |
| [`docs/prd/sentry-v1.md`](./docs/prd/sentry-v1.md) | The v1 PRD: problem statement, user stories, implementation decisions, testing seams, and out-of-scope items. |
| [`docs/adr/`](./docs/adr) | 22 architectural decision records backing the PRD, including the Vortex→Sentry rename ([ADR-0022](./docs/adr/0022-project-renamed-vortex-to-sentry.md)). |
| [`docs/agents/`](./docs/agents) | Agent-facing skill docs: issue tracker, triage labels, domain-doc conventions. |
| [`backend/README.md`](./backend/README.md) | Backend quick-start and walkthrough. |

## Status

The walking skeleton (target-environment registration → run → baseline oracle → finding → dashboard) is implemented and documented in `backend/README.md`. Authentication (real, attribution-only identity for the decision log) is the next piece — see the "Authentication" section of `CONTEXT.md` and ADR-0008. Beyond that, the PRD's remaining seams — the validation gate, the hardening lifecycle, the finding router, the triage queue, and the governance surface — are specified but not yet implemented; see `docs/prd/sentry-v1.md`'s user stories and "Testing Decisions" section for the intended build order.
