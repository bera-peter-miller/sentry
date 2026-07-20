# 10 — Invariant proposal: code-derived & bug-derived tiers

**What to build:** Candidate invariants proposed from two additional sources requiring the opt-in inference-time source-access exception: backend/resolver source + SCIP context (`code-derived` tier, medium trust) and a Jira issue + its linked PR (`bug-derived` tier, medium trust). Both are opt-in per target and confined to inference time — never a runtime dependency, and never frontend source (frontend source access is explicitly out of scope for v1). Each candidate carries attribution and confidence tier using the DSL from story 08.

**Blocked by:** 08 — Invariant DSL + deterministic checker.

**Status:** ready-for-agent

- [ ] An operator can opt a target into backend/resolver source access for `code-derived` invariant proposal (opt-in, per target)
- [ ] A candidate invariant can be proposed from resolver source + SCIP context, tagged confidence tier `code-derived`
- [ ] A candidate invariant can be proposed from a Jira issue + its linked PR, tagged confidence tier `bug-derived`
- [ ] Frontend source is never read by either path
- [ ] Both proposal paths emit structured DSL documents via structured-output APIs and carry attribution (source commit hash / Jira key)
