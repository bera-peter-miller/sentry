# 05 — Session synthesis v1: site crawl → topology → agent-authored session

**What to build:** Crawling a target URL builds a topology — a machine-readable map of the target's public interface (entry points, callable operations, inferable state transitions). A session-authoring agent (inference-time, LLM-backed) consumes the topology plus a selected persona plus a goal to author a brand-new Playwright session script, reusing the target's existing page objects/helpers/fixtures rather than rediscovering the DOM at run time. The generated spec is written into a dedicated managed clone of the target's repo — never a developer's real working checkout — pulled fresh per run. The resulting session records its synthesis source (site crawl) and persona as attribution.

This is the first working instance of session synthesis (Seam A) and replaces the walking skeleton's single fixture session with a real, agent-authored one.

**Blocked by:** 02 — Walking skeleton, 04 — Fixed persona pool.

**Status:** ready-for-agent

- [ ] Crawling a target URL produces a topology (entry points, operations, inferable state transitions)
- [ ] A session-authoring agent generates a new Playwright session script from a topology + a persona from the pool + a goal
- [ ] The generated script reuses the target's existing page objects/helpers/fixtures rather than raw DOM interaction
- [ ] The generated spec is written into a dedicated managed clone of the target's repo, pulled fresh per run — never a developer's working checkout
- [ ] The resulting session records its synthesis source (site crawl) and persona as attribution
- [ ] The agent-authored session can be executed through the same runtime path established in story 02 (oracle/baseline check/finding)
