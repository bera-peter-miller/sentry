# 17 — Finding router & shadow mode

**What to build:** An operator-configurable routing table mapping `(shape, tier, service)` — plus optional custom predicates — to one or more actions (dashboard entry, Slack, GitHub issue, email; the draft-ticket action is added in story 18). Configured in the dashboard, not code, with sensible tier-based defaults (e.g. `schema` violation → GitHub issue; `observed` → GitHub issue + Slack; `code-derived` → Slack with a confirm/file button; `bug-derived` → dashboard + weekly digest) and per-service overrides. New Sentry deployments start in shadow mode — every rule forced to dashboard-only — until the operator explicitly opts in to auto-actions. No routing rule may produce a merge-blocking action in v1.

**Blocked by:** 09 — Invariant proposal: schema & observed tiers, 10 — Invariant proposal: code-derived & bug-derived tiers, 15 — Hardening lifecycle & quarantine (needs trusted-session findings with real confidence tiers to route).

**Status:** ready-for-agent

- [ ] A routing table maps `(shape, tier, service)` + optional custom predicates to one or more actions
- [ ] The table ships with sensible tier-based defaults and is editable per service in the dashboard, no code deploy required
- [ ] A new deployment starts in shadow mode: every rule is forced to dashboard-only regardless of its configured action
- [ ] An operator can explicitly opt a deployment into auto-actions, after which configured actions (Slack, GitHub issue, email, dashboard) actually fire
- [ ] No rule can be configured to produce a merge-blocking action
- [ ] Routing decisions and config changes are recorded as decision-log entries
