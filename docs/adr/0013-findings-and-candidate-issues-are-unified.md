# A "candidate issue" is a Finding; the hardening lifecycle is the Validation gate pattern applied to sessions

The launchpad/rocket harness's design has its own vocabulary for "something worth a human's attention": a candidate issue (a failure from a *trusted* scenario), gated by a hardening lifecycle (draft → trusted, via repeated clean runs across personas), staged in a triage queue for human-gated Jira filing. Vortex v2 already had an equivalent structure for invariants: a [[finding]] (an adopted invariant violated), gated by the [[validation gate]] (candidate → adopted, via replay against observed traffic), staged in a [[triage queue]] for mixed-outcome review. Both are the same shape of thing — don't act on a signal until something has proven stable — gating two different subjects (a session vs. an invariant).

We're unifying rather than keeping two parallel pipelines: [[hardening lifecycle]] is the validation-gate pattern applied to sessions; a candidate issue is just a [[finding]] whose session hasn't yet graduated hardening (held in [[quarantine]] until it does); the harness's Jira-drafting becomes one more [[finding router]] action (**draft ticket**) rather than a separate bespoke queue. The [[triage queue]] now holds two kinds of staged item (mixed-outcome invariants, drafted tickets awaiting file/reject) instead of inventing a second review surface.

## Consequences

- The harness's root-cause grouping (dedupe N personas tripping the same bug into one drafted ticket) is preserved as a property of [[hardening lifecycle]]'s multi-persona runs, applied before findings reach the router — not specific to ticket-drafting.
- [[Decision log]] and [[reversal]] extend to session hardening status (trusted ↔ draft) with the same rules already governing invariant status, rather than the harness's triage queue being unaudited.
- No new top-level concept was needed here — this is a case where two independently-designed models turned out to already be the same shape, once translated into one vocabulary.
