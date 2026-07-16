---
status: superseded by ADR-0021 (for v1)
---

# Sessions provision brand-new synthetic personas on demand, not a fixed persona pool

A [[user persona]] a synthesized session runs as can come from a small fixed pool of proven accounts, or be provisioned fresh per session (new entitlements/subscriptions/permissions via the target's own account-management APIs). We're provisioning fresh personas on demand rather than parametrizing over a fixed pool. This trades the simplicity of a proven, zero-setup pool for [[session]] coverage that isn't capped at whatever a handful of pre-built personas happen to represent — arbitrary subscription/entitlement/permission combinations a fixed pool can't.

## Consequences

Provisioning is a write operation against the target's own backend — which is why sessions that need it require an isolated environment rather than live production/shared-staging access (see [ADR-0012](0012-environment-provisioning-stays-operator-owned-in-v1.md)).
