# 11 — Validation gate

**What to build:** Every non-schema candidate invariant is replayed against ≥500 real traffic records from the session corpus before it can fire in the oracle. Outcomes: 0 violations → auto-adopt; all violations → auto-discard (the source misread the system); mixed → do not auto-adopt, route to the triage queue (story 12) instead. Each outcome (adopt/discard/route-to-triage) is recorded as a decision-log entry. Re-validation re-runs on corpus refresh (wired fully in story 21; this story only needs the gate itself to be re-runnable on demand).

**Blocked by:** 08 — Invariant DSL + deterministic checker, 06 — Observed-traffic synthesis source (needs a session corpus with ≥500 replayable records).

**Status:** ready-for-agent

- [ ] A candidate invariant replays against ≥500 session-corpus records
- [ ] 0 violations across the replay set → the invariant auto-adopts into the oracle
- [ ] All records violate → the invariant auto-discards
- [ ] A mixed outcome (some pass, some violate) does not auto-adopt and is staged for the triage queue instead
- [ ] Every gate outcome (adopt/discard/stage-for-triage) is recorded as a decision-log entry
- [ ] The gate can be re-run on demand against the current corpus for a given candidate
