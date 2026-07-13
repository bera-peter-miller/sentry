# Triage queue is rendered as an interactive Artifact, not a static report or tracker structure

The [[triage queue]] is rendered as an interactive Artifact (sortable/filterable) rather than a generated Markdown report or a live structure in the tracker itself (e.g. an Epic with drafts as linked sub-items). A human needs to sort/filter by reproduction count and severity and skim many staged items quickly before deciding what to act on — a static Markdown dump makes that harder. Building throwaway tracker structure for items that might get rejected at triage also creates cleanup work for things that never should have existed as real tracked objects in the first place.

## Rejected

- Static Markdown report — can't be sorted/filtered, stale the moment it's generated.
- Live tracker structure (Epic + sub-items) — creates real objects for candidates that may never be approved, and cleanup work when they're rejected.
