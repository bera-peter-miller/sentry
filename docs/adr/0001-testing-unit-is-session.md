# Testing unit is a session, not a request

Vortex tests **sessions** — multi-operation sequences with shared state — rather than individual requests. Analysis of 100 recent resolved bugs across SWO and BOOM showed that the dominant regression classes (audience lifecycle, allocation math over multiple ops, "archived leaking into search") only manifest across a state-mutating sequence and would be silently missed by per-request replay.

## Consequences

- The topology, invariant DSL, session corpus, and validation gate all assume session-shaped input. Retrofitting request-level testing later is possible but non-trivial.
- Datadog trace-clusters (spans sharing a `request_id` / user session) are the natural source for the corpus.
- Session isolation is a hard requirement for the target environment (see [ADR-0005](0005-target-environment-is-operator-provided.md)) — sessions mutate state.

## Rejected

Per-request replay (Postman-collection style). Would miss ~half the target bug classes.
