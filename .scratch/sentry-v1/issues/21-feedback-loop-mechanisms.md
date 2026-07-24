# 21 — Feedback loop mechanisms

**What to build:** The mechanisms by which Sentry's invariant set improves from operator interactions, all active in v1: (1) negative-example prompt injection — retired invariants and their reasons feed future LLM proposals as few-shot negative examples, so the LLM stops repeating the same mistake; (2) confirmation-driven tier movement — invariants track `fires`/`confirmed_regressions`/`dismissed`/`refined` counts, with confirmed regressions promoting confidence tier and excessive dismissals demoting it, using asymmetric thresholds by tier so high-confidence tiers (`schema`/`observed`) aren't easily demoted; (3) corpus-refresh re-validation — as new session-corpus traffic arrives, adopted invariants are re-validated, with deploy-correlation distinguishing stale drift (no correlated deploy) from a real regression Sentry should have caught (correlated with a specific deploy).

**Blocked by:** 19 — Decision log full coverage & reversal, 06 — Observed-traffic synthesis source (corpus refresh needs an ingested, refreshable corpus).

**Status:** ready-for-agent

- [ ] A retired invariant and its retirement reason are injected into future LLM invariant-proposal prompts as a few-shot negative example
- [ ] Each invariant tracks `fires`, `confirmed_regressions`, `dismissed`, and `refined` counts
- [ ] Confirmed regressions promote an invariant's confidence tier; excessive dismissals demote it, using per-tier asymmetric thresholds (from story 20's thresholds view)
- [ ] New session-corpus traffic triggers re-validation of adopted invariants against the refreshed corpus
- [ ] A re-validation drift is classified as deploy-correlated (likely a real regression) vs. not (likely stale) based on whether it aligns with a known deploy
- [ ] All of the above are active by default in v1 — none are deferred or feature-flagged off
