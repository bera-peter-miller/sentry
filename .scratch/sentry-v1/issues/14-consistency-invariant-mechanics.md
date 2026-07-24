# 14 — Consistency invariant mechanics

**What to build:** `X-Request-Id` propagation that correlates a session's frontend actions to the backend RPCs they triggered, captured from the frontend's outgoing-request log and cross-referenced against backend structured logs during the run. This enables the consistency invariant shape (from story 08's DSL) to catch the *quiet* mismatch case — the backend returns valid data but the UI renders nothing — that the baseline check can't see because nothing crashed. Requires target backend services to propagate the inbound request ID to their own downstream calls.

**Blocked by:** 08 — Invariant DSL + deterministic checker, 02 — Walking skeleton.

**Status:** ready-for-agent

- [ ] A session tags each frontend action with an `X-Request-Id`, captured from the frontend's outgoing-request log
- [ ] The tagged request ID is cross-referenced against backend structured logs for the same run
- [ ] A consistency-shape invariant can evaluate whether the frontend's rendered state matches what the backend actually returned for a correlated request
- [ ] A quiet mismatch (valid backend response, no frontend crash, wrong/empty render) produces a consistency-invariant violation distinct from a baseline-check violation
- [ ] The mechanism documents/handles the precondition that target backend services must propagate the inbound request ID downstream
