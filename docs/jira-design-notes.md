# Jira — Design Notes

**Status:** decisions reached on 2026-05-23 during the Jira POC review.
**Companion doc:** [jira-poc.md](./jira-poc.md) — the factual POC report this complements. Also references [scip-poc.md](./scip-poc.md), [blame-poc.md](./blame-poc.md), and [scip-ai-architecture-spec.md](./scip-ai-architecture-spec.md) §11 and §13.

This file captures the reasoning behind several architectural decisions discussed alongside the Jira POC — particularly **deferring Jira embedding indefinitely**. The POC doc covers *what we built*; this one covers *what we chose not to build, and why*.

---

## Decisions reached

1. **Wrap git/Jira in scripted tools for the eventual MCP server — not raw shell exposure.** Curate the high-leverage queries; leave a bash escape-hatch for the long tail.
2. **Do not build a Jira vector index now.** Commit-message conventions already provide a deterministic code↔ticket bridge; embeddings only earn their keep for a narrow class of semantic-discovery question that we haven't yet seen real demand for.
3. **Build the in-memory SCIP↔blame↔Jira composer first** (spec recommendation #1). Measure what fraction of follow-up questions the regex bridge fails to answer, then decide on embeddings from evidence rather than speculation.

The rest of this doc is the reasoning that led there.

---

## Decision 1 — Tool surface for the eventual MCP server

**Question:** When the LLM-agent (Claude Code / Cursor / Claude Desktop) needs git or Jira data, should it run shell commands directly, or call curated tools wrapping those commands?

**Answer:** Both, depending on the question shape — but build curated tools for the predictable 80 %.

**Where scripts win (build these):**

- Aggregation queries where the answer is small but the raw data is huge. Example: `git blame` on `services/audiences` is ~9 K lines of porcelain output; the probe's aggregated `who` answer is ~15 lines. ~600× fewer tokens, same answer.
- Repeated queries — a script can cache, an LLM agent can't (no persistence across turns).
- Cross-cutting logic that shouldn't be re-derived every session — identity merging, exclude rules, ADF flattening, retry/auth handling.
- Deployed environments without shell access — MCP servers expose named tools, not bash.

**Where raw access wins (leave a bash escape-hatch):**

- One-offs the scripted tool doesn't model. `git blame -L /TODO: fix billing/,+1 foo.go` is 3 lines of output — wrapping it adds latency for no token savings.
- Exploration. When the question isn't fully formed and the next step depends on the last step's output, a fixed tool surface can't anticipate the branching.
- Small-scope queries where raw output IS the answer — `git log -3` is ~20 tokens.
- Questions the scripted tool's abstraction is wrong for (probe aggregates by author; if you want "longest-untouched line," raw blame is the shortest path).

**The pattern that emerges:** a small set of high-leverage scripted tools — `who_wrote`, `find_callers`, `recent_touches`, `jira_search`, `jira_issue` — plus a generic `run_git_command(args)` escape-hatch for the long tail. Curate the 80 %, leave the 20 % to bash.

**Maintenance reality:** every scripted tool is code you maintain forever. Build them only when the question is asked often enough to amortize the maintenance cost. Don't predict the 80 % — observe it.

---

## Decision 2 — Defer Jira vector embeddings

**Question:** Should Jira tickets be embedded into a vector DB so the agent can do semantic similarity search across them?

**Answer:** Not now. Build the regex-bridge composer first, instrument it, and decide from evidence after ~50 real questions.

### The framing question — does it help?

The grounded example: *"why isn't the same brand with multiple categories being filtered in respondent downloader?"*

**The regex bridge answers this without embeddings:**

1. SCIP → find the downloader code by symbol/file search.
2. blame → identify the SHA(s) on the suspicious filter logic.
3. Extract `SWO-\d+` from each commit message.
4. `jira-probe issue` each → requirements, edge cases, comment discussion.

This works because rocket's commits follow the convention `fix(audiences): [swo-3777] add global audience validation...`. The ticket key is *embedded in the SHA's message*, deterministically extractable.

**Where embeddings would add value (the residual):**

- A ticket discusses requirements but never produced a commit (planning ticket, design doc). The regex never finds it because there's no commit linking to it.
- A similar bug was filed for a different service — *"multi-category filter broken"* in some other downloader. Useful for duplicate detection and learned fixes.
- The original ticket's wording is stale; a sibling reframes the problem more accurately.
- The user is reporting a bug *before* any code change has been made. No SHA exists yet to bridge with.

### Probability estimate (for the framing question)

| Outcome | Estimate |
|---|---|
| Regex bridge fully answers it | **70 – 80 %** |
| Embeddings surface useful adjacent context the regex misses | **20 – 30 %** |
| Embeddings are *critical path* (regex fails entirely) | **10 – 15 %** |

So Jira embeddings would meaningfully help **~25–35 %** of the time on this kind of question. Useful, but not the bottleneck.

### Pros — what embeddings would buy

- **Semantic discovery.** *"Tickets about CSV export issues"* matches tickets that don't literally say "CSV export." JQL's `text ~` is loose lexical match; embeddings are loose conceptual match.
- **Duplicate detection.** Paste a stack trace → top-K most similar past tickets. Useful for triage.
- **Cross-domain search once code is also embedded.** If §13's code embeddings and a future Jira embeddings live in the same vector space, one query can return *both* matching symbols and matching tickets. That's the unique capability — pure JQL can't do this.
- **Greenfield bug reports.** Surface relevant tickets before the user has identified the code area.

### Cons — what embeddings would cost

- **Implementation: ~1 dev-day.** Polymorphic `embeddings(source_type, source_id, vector, model)` table (better than a `jira_embeddings` sibling table — you'll want this shape for Storybook screenshots and other sources eventually). A `RefreshJira` analogue to §13's `Refresh` (~150 LOC). Query helper + MCP tool exposure.
- **Two embedding models.** Code uses `voyage-code-2` (tuned for code); prose uses `voyage-3` (general). Two refresh loops, twice the surface area for batching/retry bugs.
- **Hidden tuning cost.** *"What counts as similar"* takes iteration. Re-runs against a golden set — *"did this query surface the right ticket?"* — probably 0.5 day spread across weeks once real users hit it.
- **Ongoing API cost: negligible.** ~$0.10 per 10 K tickets initial (Voyage). Refresh on update is incremental. Effectively rounding error.
- **Storage cost: negligible.** 1536-float vector × 8 bytes × 10 K tickets ≈ 120 MB.
- **Refresh complexity.** When a ticket's summary/description changes, the embedding has to be regenerated. Stale embeddings produce silently-wrong similarity scores — no error to catch.

### Cost summary

| Item | One-time | Ongoing |
|---|---|---|
| Implementation | ~1 dev-day | — |
| Voyage API | <$1 backfill | <$5/month |
| Storage | — | <200 MB |
| Tuning | ~0.5 day | a few hours per quarter as content drifts |
| Maintenance | — | low — same shape as §13's existing code pipeline |

### Why deferring is the right call

1. **The regex bridge covers most variants of the question we actually expect.** Embeddings have value, but it's incremental — not a blocking gap.
2. **The composer is cheap to ship first.** Spec recommendation #1 is ~80 LOC of in-memory glue. Build it in an afternoon.
3. **Evidence beats speculation.** Instrument the composer: log every question, every ticket it returned, every follow-up. After ~50 real questions, look at the residual failures and categorize them. If **>30 %** are *"I needed a ticket the regex couldn't reach,"* the ~1-day spend is justified. If **<20 %**, skip indefinitely.
4. **The §13 infrastructure is reusable later.** Voyage client, pgvector column, batch loop — already paid for. Adding Jira on top later is strictly additive, not a redesign.

### Trigger conditions for revisiting

Build Jira embeddings when *any* of:

- ≥ 30 % of agent follow-up questions are "find similar tickets" or "is this already filed."
- The team starts using the agent for triage workflows (paste stack trace, ask for context).
- Code embeddings (§13) ship and queries begin to ask *"find me tickets related to this function's behavior."*
- Specific tooling demand: someone wants to build a duplicate-ticket detector or a *"what should I work on next"* recommender.

Don't build them in advance of any of these.

---

## Spec gap captured

The architecture spec at `docs/scip-ai-architecture-spec.md`:

- **§11 (Jira enrichment)** — does not embed Jira. (Pulls tickets into Postgres as structured rows. Description handling is broken for ADF — pending spec correction documented in `jira-poc.md`.)
- **§13 (embeddings enrichment)** — only embeds code symbols (the `symbols` table). The Voyage client, pgvector column, and batch loop are reusable for Jira but the spec does not today say *"also embed Jira tickets into the same space."*

If/when the trigger conditions above are met, this gap closes with a spec amendment to §13 (polymorphic embedding table) plus a `RefreshJira` companion to §13's `Refresh`. Estimated half-day to write the amendment; ~1 dev-day to implement.

---

## Cross-references

- POC report: [jira-poc.md](./jira-poc.md)
- Sibling POCs: [scip-poc.md](./scip-poc.md), [blame-poc.md](./blame-poc.md)
- Conceptual companion for SCIP: [scip-design-notes.md](./scip-design-notes.md)
- Master spec: [scip-ai-architecture-spec.md](./scip-ai-architecture-spec.md)
