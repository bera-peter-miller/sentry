# The Finding router's "draft ticket" action is human-approved; drafting itself is automated by a write-disabled agent

The [[finding router]]'s **draft ticket** action calls a prepare-mode drafting agent automatically for every routed finding. That agent is safe to call unattended because it has no ticket-creation tool at all — it produces a fully-vetted, deduped, standard-format draft without touching the tracker, then stages it in the [[triage queue]]. A human reviews the queue, decides priority, and only the approved write itself needs a human-gated final step.

This wasn't the obvious design — a fully autonomous "propose and file" agent was the original instinct, but that's incompatible with human-in-the-loop ticket-filing tools' own safety rule that a write always needs preview-and-confirm. The prepare-mode-agent-without-write-tools split resolves this cleanly: all the research/drafting work happens autonomously, and only the actual write sits behind a human gate.

## Consequences

Only the final write needs a human in the loop; everything upstream (duplicate search, formatting, grouping) is automated per-finding as part of the router's draft-ticket action.
