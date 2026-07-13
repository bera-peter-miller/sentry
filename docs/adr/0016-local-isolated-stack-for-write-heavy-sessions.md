# The v2 self-provisioned environment is a per-app-scoped local stack, seeded from a fixture snapshot

[ADR-0012](0012-environment-provisioning-stays-operator-owned-in-v1.md) defers self-provisioning to v2. This records the intended shape of that mechanism, worked out for the launchpad/rocket target: a locally-composed stack (only the services the specific session under test actually calls, not the target's full service graph) that reference/catalog data is seeded into from a reusable fixture snapshot captured once from a real environment, rather than hand-authored or a live full-dataset replica. Nothing in this stack may write back to a shared live environment — a synthetic-user session can't be "half local, half live," since identity/authz resolution has to be consistent across the whole call chain a session touches.

Per-app scoping keeps footprint proportional to what's being tested; a seeded snapshot avoids needing to fake realistic domain data by hand.

## Consequences

When v2's operator-tooling layer is built, this is the mechanism it implements — scoped per session/target, not a single universal stack for every target vortex might one day support.
