# Runtime interacts with the target only through its public interface

At runtime, Sentry talks to the target system exclusively through its **public interface**: deployed HTTP / GraphQL / twirp endpoints, and the web UI via Playwright. Sentry does **not** read source code, run indexers (SCIP or otherwise), or depend on internal telemetry beyond what the public interface exposes (introspection, `/version`, deploy webhooks).

## Why

- **Portability**: any team can adopt Sentry without granting repo access.
- **Security posture**: source access is a substantial ask, especially for enterprises. Keeping runtime bounded to public interface is the minimum imposition.
- **Consistency**: we test what users see. If a change didn't touch the public interface, Sentry has nothing to say about it.

## Scope exception (inference time only)

Source access is permitted during the *inference* phase (proposing invariants from code) as an **opt-in onboarding step**, and only for **backend / resolver source**. Frontend source access is excluded in v1 because (a) v1 has no UX-flow invariants where it would pay off, (b) frontend code carries higher bias risk (workarounds and deliberate contract divergences encoded), and (c) LLMs are less reliable at reasoning about React state flow than about typed resolvers.

Do not preemptively relax this scope. Each future access grant should be justified per-use-case.

## Consequences

- Change detection uses only public signals: deploy webhooks, `/version` endpoints, GraphQL introspection diffs, response-shape drift.
- Sessions carry no privileged data beyond what the target's public interface returns.
