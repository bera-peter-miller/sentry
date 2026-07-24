# 20 — Governance surface dashboard

**What to build:** Dashboard UIs exposing the decision log and letting operators tune policy without a code deploy: a thresholds view (current per-tier demotion/retirement thresholds, editable); dismissal-with-reason enforcement (mandatory free-text reason for `schema`/`observed` tiers, one-click for lower tiers); a per-invariant retirement-audit timeline (adopted → refined → dismissed → retired → restored, rendered as a timeline from the decision log); reversal controls (surfacing story 19's reversal capability in the UI); and finding-router config editing (surfacing story 17's routing table as an editable UI).

**Blocked by:** 19 — Decision log full coverage & reversal.

**Status:** ready-for-agent

- [ ] A thresholds view shows current per-tier demotion/retirement thresholds and lets an operator edit them
- [ ] Dismissing a `schema`- or `observed`-tier invariant requires a free-text reason; lower tiers allow one-click dismissal
- [ ] A per-invariant retirement-audit timeline renders that invariant's full decision-log history as a readable sequence
- [ ] An operator can propose and view reversals directly from this surface (using story 19's reversal mechanics)
- [ ] Finding-router routing rules (story 17) are editable from this surface, versioned via the decision log
