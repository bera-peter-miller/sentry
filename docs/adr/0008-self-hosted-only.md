# Self-hosted deployment for the indefinite future

Vortex is deployed fully self-hosted inside the target organization. No SaaS component, no cross-tenant data flow, no control-plane / data-plane split. Real customer traffic, session corpus, and mirror-environment access never leave the operator's perimeter.

## Why

- **Immediate customer is our own team.** Building SaaS infra to serve one internal team is over-engineering.
- **Data sensitivity.** The session corpus is derived from real customer traces; mirror environments contain (copies of) real customer data. Keeping this inside the operator's perimeter is the reason a security team would even entertain deploying Vortex.
- **Reversibility.** It is straightforward to lift-and-shift a self-hosted product into a control-plane / data-plane split later. Walking back a SaaS-first architecture is not.

Authentication exists only for **attribution** of decision-log entries (see [ADR-0007](0007-append-only-decision-log.md)) — not for authorization. Everyone with dashboard access is an operator. Roles / RBAC are premature complexity for a small internal team.

## Consequences

- LLM calls for invariant proposal go out from the operator's environment using their own API keys. No LLM-provider account is centralized.
- No cross-org invariant sharing / pattern library in v1. Each deployment starts from scratch (though observed-traffic mining should quickly yield a useful invariant set).
- Onboarding a second org (if ever) is a fresh deploy, not a tenant provision.

## Rejected

- **Fully SaaS** — data-exfiltration ask too large; would gate enterprise adoption.
- **Control-plane / data-plane split** — deferred indefinitely. Reconsider only if Vortex expands beyond a single-org customer.
