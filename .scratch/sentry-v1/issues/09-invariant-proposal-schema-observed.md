# 09 — Invariant proposal: schema & observed tiers

**What to build:** Candidate invariants proposed via structured-output APIs from two sources: the GraphQL/twirp type system (`schema` tier — always trusted, structural) and statistical regularities observed in the session corpus (`observed` tier — high trust). Each candidate carries attribution (`source`, commit-hash where applicable, adoption timestamp once adopted, sessions-validated) and its confidence tier, using the DSL from story 08.

**Blocked by:** 08 — Invariant DSL + deterministic checker, 06 — Observed-traffic synthesis source (needs a session corpus to derive `observed`-tier regularities from).

**Status:** ready-for-agent

- [ ] A candidate invariant can be proposed from the GraphQL/twirp type system, tagged confidence tier `schema`
- [ ] A candidate invariant can be proposed from statistical regularities in the session corpus, tagged confidence tier `observed`
- [ ] Both proposal paths emit structured DSL documents (from story 08's shapes) via structured-output APIs — never freeform text
- [ ] Every proposed candidate carries attribution (source, sessions-validated where applicable)
- [ ] Proposed candidates are staged as *candidates*, not yet adopted (adoption is story 11's validation gate)
