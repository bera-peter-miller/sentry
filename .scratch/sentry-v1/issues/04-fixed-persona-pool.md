# 04 — Fixed persona pool & multi-persona session runs

**What to build:** During onboarding, an operator hands Sentry a small fixed catalog of pre-built persona credentials (e.g. `admin-user`, `free-tier-user`, `enterprise-user`) — the same handoff shape as target-environment access. A session can be run under a selected persona from this pool. No session provisions its own account; the pool requires no write access to the target's own account-management APIs. The app surfaces whether the operator's pool actually contains ≥2 relevantly different persona shapes for a given target, since later stories (hardening lifecycle, 15) depend on that.

**Blocked by:** 02 — Walking skeleton.

**Status:** ready-for-agent

- [ ] An operator can configure a fixed catalog of persona credentials during onboarding
- [ ] A session run can select a specific persona from the pool
- [ ] The fixture session from story 02 can be re-run under at least two different personas
- [ ] The dashboard surfaces whether the current pool has ≥2 distinct persona shapes for a target (visible onboarding signal, not a silent gap)
- [ ] No code path calls the target's own account-management APIs to create a persona
