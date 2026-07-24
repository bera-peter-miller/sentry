# 02 — Walking skeleton: target environment → fixture session → baseline check → finding → dashboard

**What to build:** An operator can register a target environment (base URL + auth material). A single fixture Playwright session executes end-to-end against it. The always-on baseline check (Playwright assertion failure, frontend `pageerror`/console error, backend 5xx/Twirp error) runs as the oracle over that run — no invariants, no LLM, no session synthesis yet. A baseline-check violation emits a fully-classified finding (shape `baseline`, tier `structural`, service, version/build SHA, attribution refs). The finding is visible on a minimal dashboard list. Every state change so far (at minimum, finding creation) is recorded as an append-only decision-log entry `{who, when, action, reason, prior-state}`, with `who` a stubbed identity until story 03 lands real auth.

This is the tracer bullet every later story extends — it establishes `TargetEnvironment`, `Session`, `Oracle`/baseline check, `Finding`, and `DecisionLog` as real, working pieces across every layer (schema, execution, API, dashboard UI), not a design doc.

**Blocked by:** None — can start immediately.

**Status:** ready-for-agent

- [ ] An operator can register a `TargetEnvironment` (base URL + auth material) through the app
- [ ] A fixture Playwright session runs against a registered target environment
- [ ] The baseline check evaluates the run for hard failures (assertion failure, frontend pageerror/console error, backend 5xx/Twirp error) with no authoring or opt-in step
- [ ] A baseline-check violation emits a `Finding` with full classification (shape=`baseline`, tier=`structural`, service, version/build SHA, attribution refs)
- [ ] The finding appears on a minimal dashboard list view
- [ ] Finding creation is recorded as an append-only decision-log entry (`who`/`when`/`action`/`reason`/`prior-state`), replayable to derive current state
- [ ] A clean run (no baseline violation) produces no finding
