# Frontend↔backend coverage mapping via X-Request-Id propagation, not a new tracing pipeline

The **Consistency** invariant shape ([ADR-0011](0011-hard-failures-are-a-baseline-check.md)) needs to correlate a session's frontend actions with the backend RPCs they triggered. This works by tagging each session/action with a unique `X-Request-Id` header, capturing the frontend's own outgoing-request log for that session, and cross-referencing against backend structured logs (which already tag inbound calls with a request ID, and can be made to honor a client-supplied one instead of always minting their own) tailed during the run. This needs no new tracing/APM infrastructure beyond what a typical service stack already logs.

## Consequences

Requires that a target's backend services forward the inbound `X-Request-Id` on their own downstream calls — without that propagation, the ID stops at the first hop and doesn't reach the services a request fans out to.
