# Runtime is pure session replay; the agent lives at inference time

In v1, Vortex runs **no LLM at test-execution time**. The runtime loop pulls sessions from the corpus (real Datadog traces), sends them at the target, and evaluates adopted invariants against the responses. All LLM work — proposing invariants from code, docs, or bug history — is confined to the *inference* phase, which runs offline / on-demand.

## Why

- **Determinism**: developers relying on Vortex to gate ship decisions cannot tolerate a non-deterministic runtime.
- **Cost**: LLM calls at runtime scale with N sessions × M invariants per run. Per-run LLM cost would be unbounded and unbudgetable.
- **Failure modes**: LLM APIs are external dependencies with their own outages. A test suite that fails because OpenAI/Anthropic is having a bad day is worse than no test suite.
- **Scope**: novel session synthesis at runtime (the "truly agentic" version of Vortex) is a significant undertaking with unclear ROI until replay-based v1 has proven itself.

## Consequences

- The **"agentic" positioning** of Vortex refers to inference-time invariant proposal, not runtime session generation. Marketing / positioning should reflect this.
- Coverage expansion beyond raw replay comes from *parameter perturbation* of recorded sessions in v1 stretch, not from LLM authoring.
- Novel session synthesis by an LLM is deferred to v2, contingent on replay-based v1 catching real bugs.
