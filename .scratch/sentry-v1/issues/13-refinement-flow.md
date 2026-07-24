# 13 — Refinement flow

**What to build:** The alternative to outright retirement for a mixed-outcome candidate invariant. From the triage queue (story 12), an operator classifies the violating sessions (e.g. "these 10 are all admin users"); Sentry asks the LLM to propose a refined candidate with a `when` guard capturing that classification, using the DSL from story 08. The refined candidate re-runs the validation gate (story 11). A clean re-run adopts it. This is the primary self-improvement lever — "the LLM was almost right" becomes "the LLM was right" instead of the candidate being thrown away.

**Blocked by:** 12 — Triage queue Artifact.

**Status:** ready-for-agent

- [ ] From a triage-queue item, an operator can classify the violating sessions with free-text input
- [ ] Sentry proposes a refined invariant candidate with a `when` guard derived from that classification
- [ ] The refined candidate re-enters the validation gate (story 11) rather than being adopted directly
- [ ] A clean re-run gate outcome adopts the refined candidate; a mixed/failed outcome returns it to the triage queue
- [ ] The refinement action (proposal + re-gate outcome) is recorded in the decision log, referencing the original mixed-outcome candidate
