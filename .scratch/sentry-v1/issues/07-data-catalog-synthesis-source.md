# 07 — Data-catalog synthesis source

**What to build:** A crawl of the target's database schema plus its underlying data, wired in as a third selectable synthesis source for the session-authoring agent (story 05). The data catalog gives the agent real entities and values to test with (e.g. a real brand ID with a real subscription) instead of guessing at plausible-looking placeholders. Distinct from the session corpus (traffic, not data) and from topology (interface, not the data behind it).

**Blocked by:** 05 — Session synthesis v1.

**Status:** ready-for-agent

- [ ] Crawling a target produces a data-catalog snapshot of its DB schema and underlying data
- [ ] The session-authoring agent can select the data catalog as a synthesis source, alone or alongside site-crawl topology and/or observed traffic
- [ ] A session authored using the data catalog uses real entities/values (not placeholders) and records the data catalog as attribution
