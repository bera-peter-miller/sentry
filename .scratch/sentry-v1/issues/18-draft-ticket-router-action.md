# 18 — Draft-ticket router action

**What to build:** The finding router's "draft ticket" action, which calls a fully automated, write-disabled drafting agent for every finding routed to it. The agent dedupes against existing drafts/tickets, formats a standard-format draft, and stages it in the triage queue (reusing story 12's queue — a drafted-ticket finding is the second item shape the queue holds, alongside mixed-outcome invariants). The drafting agent has no ticket-creation tool available to it at all; only a human's final approval performs the actual tracker write.

**Blocked by:** 17 — Finding router & shadow mode, 12 — Triage queue Artifact.

**Status:** ready-for-agent

- [ ] An operator can route a `(shape, tier, service)` combination to the "draft ticket" action
- [ ] A routed finding triggers a write-disabled drafting agent with no ticket-creation tool available to it
- [ ] The agent dedupes the draft against existing triage-queue items/tickets before staging a new one
- [ ] The staged draft appears in the same triage queue Artifact as mixed-outcome invariants (story 12), as a distinct item shape
- [ ] A human can approve (file the real ticket) or reject a staged draft from the queue
- [ ] Only the human-approved action performs the actual tracker write — no automated path files a ticket
