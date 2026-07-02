# Append-only decision log with reversal

Every state change to invariants, findings, triage decisions, and router config is an **append-only record**: `{who, when, action, reason, prior-state}`. The current state of any entity is derived by replaying its log. Any decision can be **reversed** by an authenticated operator; reversal is itself a new record referencing the original — never an erasure.

## Why

The feedback loops that make Vortex self-improving (dismissal → demotion, tier promotion, refinement, retirement) are only trustworthy if they're auditable. Without a log, self-reinforcing wrong behavior (habitual dismissals silently demoting correct invariants) is invisible; the tool would decay in ways nobody could diagnose. With the log, the pattern "this invariant was dismissed 5 times and then caught a real bug in month 12" is directly observable — and can flag the historical dismissals as suspect.

## Consequences

- **Reversal that changes an invariant's active status** (adopt / retire / refine) triggers a fresh validation-gate replay against the current corpus, to prevent placing the system in an incoherent state.
- **Historical facts are sticky**: a `confirmed_regression` event survives even if the invariant is later retired, because the historical bug did happen.
- **Every dashboard action requires an authenticated user** (see [ADR-0008](0008-self-hosted-only.md)) — no anonymous state changes.
- **Storage growth is unbounded** by design. Log retention / rotation policy is an operational concern to work out separately, but the log itself is source of truth and should not be aggressively pruned.
