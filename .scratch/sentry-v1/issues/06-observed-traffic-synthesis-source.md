# 06 — Observed-traffic synthesis source

**What to build:** Session-corpus ingestion from Datadog trace-clusters (multiple spans sharing a request/user session), wired in as a second selectable synthesis source for the session-authoring agent introduced in story 05. Observed traffic informs realistic *operation sequences* a real user actually performed — the authoring agent can now draw on real traffic instead of only the site-crawl topology. The session corpus itself is not executed; it's raw material for synthesis and (later) ground truth for the validation gate (story 11).

**Blocked by:** 05 — Session synthesis v1.

**Status:** ready-for-agent

- [ ] Datadog trace-clusters are ingested into a session corpus (trace-cluster = spans sharing a request/user-session identifier)
- [ ] The session-authoring agent can select observed traffic as a synthesis source, alone or alongside the site-crawl topology
- [ ] A session authored from an observed-traffic source records that source as attribution
- [ ] Ingested corpus records are queryable in a form the validation gate (future story) can later replay against
