# 16 — Finding grouping by root-cause key

**What to build:** When the same session runs across multiple personas (during hardening or afterward), resulting findings that share a root-cause key — critical path + failing operation + error type — are grouped into a single finding before reaching the finding router, annotated with a reproduction count across personas. This prevents hardening a session across personas (story 15) from spamming near-duplicate alerts.

**Blocked by:** 15 — Hardening lifecycle & quarantine.

**Status:** ready-for-agent

- [ ] A root-cause key is computed for a finding from (critical path, failing operation, error type)
- [ ] Findings sharing a root-cause key across different persona runs are merged into one finding
- [ ] The merged finding is annotated with a reproduction count reflecting how many persona runs produced it
- [ ] Grouping happens before the finding reaches the finding router (future story 17), not after
- [ ] A finding with a unique root-cause key (no other matching finding) is unaffected — passes through as-is
