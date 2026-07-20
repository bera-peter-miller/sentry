# 15 — Hardening lifecycle & quarantine

**What to build:** A newly-authored session starts in `draft` status. Its failures are held in quarantine — visible as "unconfirmed — still hardening," not discarded and not routed to the finding router. After 5 consecutive clean runs across ≥2 distinct personas, the session graduates to `trusted`. Only a trusted session's failures become findings that reach the finding router (future story 17); a draft session's failures never do. This is the validation-gate pattern applied to the session itself rather than to a candidate invariant.

**Blocked by:** 02 — Walking skeleton, 04 — Fixed persona pool.

**Status:** ready-for-agent

- [ ] A newly-authored session starts in `draft` status
- [ ] A draft session's oracle failures are held in quarantine, visible as "unconfirmed — still hardening"
- [ ] Quarantined failures are not discarded and remain visible if the session later stabilizes and the failure recurs
- [ ] After 5 consecutive clean runs across ≥2 distinct personas, a session transitions to `trusted`
- [ ] Only a `trusted` session's failures are eligible to become findings; a `draft` session's failures never emit a finding
- [ ] The status transition (`draft` → `trusted`) is recorded as a decision-log entry
