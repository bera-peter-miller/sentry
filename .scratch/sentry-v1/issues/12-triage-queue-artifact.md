# 12 — Triage queue Artifact

**What to build:** An interactive, sortable/filterable Artifact (not a static Markdown report or throwaway structure) surfacing candidate invariants with a mixed validation-gate outcome ("this invariant fails on 10/500 sessions: pre-existing bug, or wrong rule?"). A human reviews and classifies each: adopt, discard, or send to refinement (story 13). This establishes the triage queue as a real, working surface — story 18 later adds the second item shape (drafted tickets) to the same queue.

**Blocked by:** 11 — Validation gate.

**Status:** ready-for-agent

- [ ] Mixed-outcome candidate invariants from the validation gate appear in an interactive Artifact
- [ ] The queue is sortable/filterable (e.g. by violation rate, invariant shape, tier)
- [ ] A human can classify a queued item as adopt, discard, or send-to-refinement
- [ ] Each classification decision is recorded as a decision-log entry
- [ ] A classified item leaves the active queue (adopted/discarded items don't linger as if still pending)
