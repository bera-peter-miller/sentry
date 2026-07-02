# Invariants are a structured DSL; LLM is proposer, never judge

Invariants are stored in a small structured JSON DSL with a closed set of shapes — `filter`, `sequence`, `numerical`, `contract` — plus optional `when` guards. Evaluation is a deterministic checker; **no LLM in the runtime evaluation loop**. The LLM is a *proposer* (writes DSL via structured-output APIs); it is never a *checker* (evaluates responses).

## Why

LLM-as-judge tools compound false positives (LLM proposes AND evaluates) and destroy signal quality. Structured DSL is reviewable, versionable, auditable; every alert links to a rule a human can inspect and dispute. Expressiveness is bounded by design — invariants that don't fit the closed shape set simply can't be expressed in v1. That's a feature, not a limitation.

## Consequences

- The DSL is versioned. Stored invariants must evaluate under the current version or migrate explicitly.
- The checker is small enough to fully unit-test — its correctness is what makes every finding believable.
- Shapes not in the set (UX-flow assertions, freeform semantic judgment) are deferred to v2 and require new DSL work, not a runtime shortcut.

## Rejected

- **Executable-code invariants** (arbitrary Go/Python) — most expressive, but opaque, requires a sandbox, LLMs unreliable at writing full programs.
- **Natural-language invariants evaluated by an LLM at runtime** — unbounded false-positive rate; a well-known trap that has killed multiple "AI QA" products.
