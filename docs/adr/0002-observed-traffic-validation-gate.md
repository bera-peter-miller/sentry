# Observed traffic is the validation gate for candidate invariants

Every non-schema candidate invariant must be replayed against ≥N observed sessions from real Datadog traffic (starting N = 500) before it is adopted. Clean pass → adopt. All violations → discard. Mixed → triage queue, no auto-adoption.

## Why

In a testing tool, the tolerable false-positive rate is functionally zero — one 3am false alert destroys developer trust. Observed traffic is the only source that reflects the system's actual current behavior; documentation lies, tests lie, LLMs hallucinate. Any candidate invariant that disagrees with real production traffic is either wrong or points at a pre-existing bug; either way it doesn't belong in the automated oracle without a human decision.

## Consequences

- **Zero coverage on cold paths** (paths without sufficient observed traffic). Accepted trade-off — the bug data shows the target regressions are on hot paths anyway.
- Onboarding naturally produces a **"suspected pre-existing bugs" report** from mixed-outcome candidates. This is promoted from side effect to explicit day-one deliverable.
- Adopted invariants must be re-validated on corpus refresh (see [ADR-0007](0007-append-only-decision-log.md) for how state changes are recorded).

## Rejected

- LLM-only judgement (no traffic gate) — unbounded false positives.
- Human-review-first for every candidate — doesn't scale; validation gate does most of the filtering automatically.
