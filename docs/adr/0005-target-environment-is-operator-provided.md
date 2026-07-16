# Sentry is a client of a target environment; the operator provisions it

Sentry does not provision, seed, or manage the environment it tests against. The operator provides a target environment — recommended: an isolated **mirror** of production (or staging) with copied data — and Sentry interacts with it purely as a client.

## Why

Sentry is *destructive* — it mutates state as part of realistic sessions (create audience, archive, save filter, allocate brands). Running against real production would cause data corruption and performance risk; running against shared staging would collide with other users. An isolated mirror gives Sentry freedom to run without touching real data or real users.

But *how* the mirror is provisioned (Postgres dump, ES snapshot, logical replication, ephemeral env) depends on the target org's infrastructure. Baking a specific mechanism into Sentry would tie the product to one deployment shape. Instead, Sentry requires only that the mirror's public interface behaves closely enough to production that invariants derived from prod traffic still apply.

## Consequences

- Sentry ships with **no environment-management component**. Its interface to the world is: "here's a base URL and auth material — go."
- The operator owns environment lifecycle, including refresh cadence and data anonymization if required.
- Pointing Sentry at real staging or dev for one-off investigation of a known bug is permitted but explicitly not the default operating mode.
