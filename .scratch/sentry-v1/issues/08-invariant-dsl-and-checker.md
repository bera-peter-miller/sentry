# 08 — Invariant DSL + deterministic checker

**What to build:** A small structured JSON language with a closed set of invariant shapes — filter, sequence, numerical, contract, consistency — each carrying an optional `when` guard, versioned explicitly (stored invariants evaluate under the current version or migrate explicitly). A deterministic checker evaluates an invariant document against a session's operations/responses — the LLM is never the checker, only ever a proposer via structured-output APIs (future stories). This is called out in the PRD as small enough, and important enough, to fully unit-test independent of the rest of the runtime.

**Blocked by:** 02 — Walking skeleton (needs the oracle/session-run shape to evaluate against).

**Status:** ready-for-agent

- [ ] The DSL supports all five shapes: filter, sequence, numerical, contract, consistency
- [ ] Every invariant document may carry an optional `when` guard scoping it to a request-context predicate
- [ ] The DSL is versioned; a stored invariant evaluates under its version or requires an explicit migration
- [ ] A deterministic checker evaluates an invariant document against a session run's operations/responses and returns pass/violation — no LLM call in this path
- [ ] The checker is fully unit-tested against fixture invariant documents and fixture session-run data, independent of a live target
