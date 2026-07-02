# Vortex is a client of a target environment; the operator provisions it

Vortex does not provision, seed, or manage the environment it tests against. The operator provides a target environment — recommended: an isolated **mirror** of production (or staging) with copied data — and Vortex interacts with it purely as a client.

## Why

Vortex is *destructive* — it mutates state as part of realistic sessions (create audience, archive, save filter, allocate brands). Running against real production would cause data corruption and performance risk; running against shared staging would collide with other users. An isolated mirror gives Vortex freedom to run without touching real data or real users.

But *how* the mirror is provisioned (Postgres dump, ES snapshot, logical replication, ephemeral env) depends on the target org's infrastructure. Baking a specific mechanism into Vortex would tie the product to one deployment shape. Instead, Vortex requires only that the mirror's public interface behaves closely enough to production that invariants derived from prod traffic still apply.

## Consequences

- Vortex ships with **no environment-management component**. Its interface to the world is: "here's a base URL and auth material — go."
- The operator owns environment lifecycle, including refresh cadence and data anonymization if required.
- Pointing Vortex at real staging or dev for one-off investigation of a known bug is permitted but explicitly not the default operating mode.
