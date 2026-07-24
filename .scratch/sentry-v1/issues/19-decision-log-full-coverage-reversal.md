# 19 — Decision log full coverage & reversal

**What to build:** Every state change to an invariant, a session's hardening status, a finding, a triage decision, or router config is an append-only `{who, when, action, reason, prior-state}` record — current state is always derivable by replaying the log, nothing is silently overwritten. Any decision-log entry is reversible by an authenticated operator; the reversal is itself a new entry referencing the original, never an erasure. A reversal that changes an invariant's active status re-triggers the validation gate (story 11) against the current corpus; a reversal that changes a session's hardening status re-triggers the hardening run (story 15). Some facts (e.g. a `confirmed_regression` count) are sticky — they survive a later reversal of the record that produced them.

**Blocked by:** 11 — Validation gate, 15 — Hardening lifecycle & quarantine, 17 — Finding router & shadow mode, 03 — Attribution-only authentication (reversal must attribute to a real operator).

**Status:** ready-for-agent

- [ ] Every state change across invariants, session hardening status, findings, triage decisions, and router config produces an append-only decision-log entry
- [ ] Current state of any of these entities is derivable purely by replaying its decision log
- [ ] An authenticated operator can reverse any decision-log entry; the reversal is recorded as a new entry referencing the original, never an in-place erasure
- [ ] Reversing an invariant's active-status change re-triggers the validation gate against the current session corpus
- [ ] Reversing a session's hardening-status change re-triggers the multi-persona hardening run
- [ ] A designated sticky fact (e.g. `confirmed_regression` count) survives a later reversal of the record that produced it
