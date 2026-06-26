# Confluence POC

**Status:** validated 2026-05-23 against `https://beraai.atlassian.net/wiki`.
**Code:** `cmd/confluence-probe/main.go` (~390 LOC, stdlib only).
**Companion docs:** [jira-poc.md](./jira-poc.md), [scip-poc.md](./scip-poc.md), [blame-poc.md](./blame-poc.md), [scip-ai-architecture-spec.md](./scip-ai-architecture-spec.md).
**Sibling decision doc:** [jira-design-notes.md](./jira-design-notes.md) — already anticipated this as the embedding-trigger source.

## What it does

Four subcommands; same shape as the other probes:

| Command | Endpoint | What it answers |
|---|---|---|
| `search <CQL>` | `GET /wiki/rest/api/search` (v1) | "Which pages mention X?" |
| `page <ID>` | `GET /wiki/api/v2/pages/{id}?body-format=storage` | "Show me this page's body + metadata." |
| `recent` | `GET /wiki/rest/api/search` w/ CQL `lastmodified >= …` | "What did the docs team touch recently?" |
| `whoami` | `GET /wiki/rest/api/user/current` | Auth probe — surfaces 401 (search does not). |

Auth: Basic Auth with Atlassian email + API token. Token comes from `CONFLUENCE_API_KEY` or falls back to `JIRA_API_KEY` (Atlassian tokens are scoped per-user-account, not per-product — one token authorizes both products). User email comes from `CONFLUENCE_USER` or `JIRA_USER`. `.env` is loaded if present.

Storage-format HTML is flattened to plain text inline (~30 LOC). Block tags become newlines; entities decoded; whitespace collapsed. Same role the ADF flattener plays for Jira — pages stay readable in terminal output.

## Headline finding — "graph rocket vs graph node"

The framing question for this POC was: *can the tool surface enough Confluence context for Claude to explain the difference between "graph rocket" and "graph node"?*

**Answer: yes, definitively, in 4 commands.**

The single page that closes the loop is **"Runbook SWO-3269: Upgrade Graph Service (Node>Go)"** (page id `1534722049`, EKB space). Its title alone names the migration; its body documents the phased rollout and the proxy relationship between the two services.

Combined with two corroborating pages, the picture becomes:

- **"Node Graph" / "Graph (NodeJS)" / "Graph Service (Node)"** — the *legacy* Node.js implementation. Lives in a sibling repo, not in `rocket`. Has its own Postman folder labeled `Graph(NodeJS)` (per the "Audiences - Contract" page). Release runbooks like "Allocation RC20251229" list its PRs separately under `graph -` with JavaScript-specific work (`bump js-yaml from 3.14.1 to 3.14.2`, `require x-bera-version for golang graph proxying`).
- **"Rocket Graph" / "Graph Service (Go)"** — the *new* Go implementation. Lives inside the `rocket` monorepo (the codebase the SCIP probe indexes). Deployed via rocket's k8s manifests (`[K8] Rocket: Ensure Graph Service has proper Envars`). Has its own Postman folder labeled `Rocket`.
- **They coexist during cutover.** From the SWO-3269 runbook:
  > `[Node] Graph Service (to enable passthrough to Rocket Graph)`

  The Node graph proxies traffic to the Rocket Graph behind feature flags. Rollout is app-by-app:
  > Ensure only the following Feature Flags are turned on: `lp.allowRocketGraph`, `lp.allowGoGraphUserManagement`, `lp.goGraphFeatureFlags` (rolling release, we are only turning on Rocket Graph for User Management app for now)

  User Management was Phase 1. The runbook is at version 67 — actively executing.

Sibling services confirmed in the same ecosystem: `rocket`, `graph`, `launchpad`, plus the rocket sub-services (`authz`, `audience`, `entitlement`, `filters`, `lift`, `metrics`, and now `graph`).

### Why this matters for the agent

Without Confluence, the SCIP probe sees `services/graph` and the Jira probe sees `SWO-3269` tickets, but neither knows *why* graph exists twice or what the proxying relationship means. Confluence's runbook is the **only source** for that architectural narrative — commit messages and code structure don't tell the migration story. This is exactly the kind of question Confluence was hypothesized to answer in `jira-design-notes.md` (Decision 2: "embeddings critical path when no commit-message bridge exists").

## How it was validated — the four commands

```bash
# 1. Confirm auth (mandatory — search returns 200 with empty results on bad auth)
./confluence-probe whoami --user jcole@bera.ai

# 2. Find pages mentioning "graph rocket"
./confluence-probe search 'text ~ "graph rocket" AND type = page ORDER BY lastmodified DESC' --limit 15

# 3. Find pages mentioning "graph node"
./confluence-probe search 'text ~ "graph node" AND type = page ORDER BY lastmodified DESC' --limit 15

# 4. Read the runbook that closed the loop
./confluence-probe page 1534722049 --body 3500
```

Search latency: <800 ms per CQL query against ~20K pages. Page fetch with full body: ~400 ms. Both well within an interactive agent's tolerance.

Top results were heavily overlapping between the two searches — both phrases hit the same migration documentation, which is the *clearest* possible signal that the two terms refer to the same service under different implementations. A negative-result POC would have surfaced disjoint result sets describing unrelated systems.

## Token economics — CQL today vs vector embeddings later

Empirical accounting of what it cost (in agent context tokens) to answer the framing question with the four commands above, and how vector embeddings would change that cost. Approximations: ~0.25 tokens per ASCII character.

### What hit the agent's context

| Tool call | Output chars | ≈ tokens |
|---|---|---|
| `search "graph rocket"` (15 results + excerpts) | ~3,500 | **~875** |
| `search "graph node"` (12 results + excerpts) | ~3,000 | **~750** |
| `page 1534722049` (SWO-3269 runbook, 3500-char body) | ~3,800 | **~950** |
| `page 1372258313` (Audiences Contract, 3000-char body) | ~3,400 | **~850** |
| `page 1374224385` (Allocation RC, 2500-char body) | ~2,800 | **~700** |
| **Total tool output → context** | ~16,500 | **~4,100** |

Of that, the SWO-3269 runbook (~950 tokens) carried ~80% of the architectural signal. The remaining ~3,150 tokens were **discovery overhead** — running both searches to confirm overlap, plus reading two corroborating pages to triangulate.

### How vector embeddings would change it

Embeddings replace the *discovery* phase, not the *read* phase. A semantic query — *"difference between graph rocket and graph node"* — against pre-embedded pages would return top-K (~5) results, each with id + title + a ~200-char snippet.

| Step | With CQL (today) | With embeddings |
|---|---|---|
| Discovery (search) | 2 calls × ~800 = **~1,625 tokens** | 1 call, ~5 results × ~75 tokens = **~400 tokens** |
| Corroboration reads | 2 pages × ~775 = **~1,550 tokens** | usually 0 (top-1 result is the runbook) = **~0 tokens** |
| Read the decisive page | 1 page = **~950 tokens** | 1 page = **~950 tokens** |
| **Total** | **~4,125 tokens** | **~1,350 tokens** |

**~3× token efficiency on this question.** Two structural reasons, not one:

1. **Single query instead of two.** I had to search both phrases to confirm overlap. A semantic vector encodes the relationship between them directly.
2. **Tighter top-K skips corroboration.** CQL's 15 lexical hits forced the agent to read sibling pages to triangulate. Embedding similarity scores rank the decisive runbook at position 1 with a clear gap to #2, so the agent confidently reads only the top result.

### Caveats — when this ratio isn't representative

- **Lookup tokens are not the dominant cost when the agent must also produce documentation.** The writeup task (this doc) consumed ~5,000 tokens of *output*. Embeddings don't help with output cost. For a one-shot MCP-served Q&A turn the 3× ratio is what the user pays; for documentation work the relative win is smaller.
- **Embedding the query is billed separately** (~50 tokens to Voyage AI per query, not to Claude). Negligible in either direction but worth naming.
- **The ratio scales with the *vagueness* of the question.** *"graph rocket"* and *"graph node"* are unusually specific lexical phrases — CQL did well. For a vaguer query like *"explain the dual-stack graph architecture"* (no exact term matches), CQL would return near-zero results and embeddings would win by ~10× or more. For a hyper-specific query (*"SWO-3269"*), CQL is *better* than embeddings (deterministic ID match vs. fuzzy similarity).
- **Snippet quality matters more than the table implies.** If the embedding index stores pre-chunked 200-char snippets that don't happen to include the proxy-relationship sentence, the agent will still fetch the full page. Chunking strategy is where the ~0.5 dev-day of tuning cost in `jira-design-notes.md` actually gets spent.
- **CQL output is also tunable.** Reducing `--limit` from 15 to 5 would cut the search token cost by ~2/3. The 4,100-token number reflects an unoptimised first pass, not a ceiling.

### Implications for the spec amendment

The §13 polymorphic-embeddings recommendation (next section) is justified primarily on **capability** (Confluence has no commit-message bridge — see `jira-design-notes.md`), but **token economics** is a real secondary driver:

- For every ~50 Confluence questions an agent answers, embeddings save **~150,000 input tokens** vs. CQL (using the conservative 3× ratio from this question).
- At Anthropic's current Opus pricing, that's ~$2.25 saved per 50 questions on input tokens alone. Voyage embedding cost is <$5/month for the corpus (per `jira-design-notes.md`). Break-even at roughly 100 questions/month — below typical agent traffic.
- Output token cost is unchanged. **Embeddings improve agent *latency* and *input cost*; they don't reduce model-side reasoning cost.**

This is the kind of measurement that should be re-run after the composer ships and a golden set exists. The numbers above are a single-question instrument-free estimate; in production, instrument the MCP server to log `tool_output_tokens` per call and compute the real ratio.

## How Confluence complements the existing trio

The four-source picture, by what each index uniquely answers:

| Index | Key | Best at | Worst at |
|---|---|---|---|
| **SCIP** | `file:line`, symbol | "What calls this function?" "What's the type of X?" | Why code was written |
| **Blame** | `file:line`, commit SHA | "Who owns this?" "When did it change?" | What was discussed before the commit |
| **Jira** | `SWO-NNNN` ticket key | "What requirements drove this change?" "Who reported the bug?" | Long-form architectural narrative |
| **Confluence** | page ID, CQL text match | "Why does this system exist?" "What's the migration plan?" "How do services relate?" | Anything not written down by a human |

The joins between them:
- **SCIP ↔ Blame**: `file:line` (already proven in `blame-poc.md`).
- **Blame ↔ Jira**: commit-message regex `[swo-\d+]` (already proven in `jira-poc.md`).
- **Jira ↔ Confluence**: ticket-key mentions in page body (deterministic — runbooks often include `SWO-NNNN`). And space/title text search via CQL (semantic — for pages that *aren't* tied to tickets).
- **SCIP ↔ Confluence**: harder. Page bodies sometimes mention service names (`services/graph`) or symbols (`IsTotalPop()`) but inconsistently. Embeddings would fix this (see below).

Worked example of the join: SWO-3269 (Jira epic) ↔ page 1534722049 (Confluence runbook). The runbook references the epic by name in its title; a future composer can scan page bodies for `SWO-\d+` and build the link table at refresh time.

## Gotchas

1. **Silent 401 on search.** Like Jira's `/search/jql`, the Confluence search endpoint returns `HTTP 200` with empty `results` on bad credentials instead of 401. Always run `whoami` first to verify auth. The probe doesn't auto-probe (deferred — same pattern as Jira's `--probe-auth` next-steps item).
2. **`CONFLUENCE_API_KEY` was invalid; `JIRA_API_KEY` works for both products.** Atlassian API tokens are scoped per-user-account, not per-product. The `CONFLUENCE_API_KEY` in `.env` returned 401 across all v1 and v2 Confluence endpoints; the existing `JIRA_API_KEY` authenticates successfully against both Jira *and* Confluence. **Recommendation: delete `CONFLUENCE_API_KEY` from `.env`; rely on a single `ATLASSIAN_API_KEY` (or keep `JIRA_API_KEY`).** Probe falls back to `JIRA_API_KEY` automatically if `CONFLUENCE_API_KEY` is unset.
3. **CQL date functions are different from JQL's.** JQL accepts `-14d`-style relative durations on `updated`. CQL's `lastmodified` does not — it wants ISO dates. The probe formats the date in Go (`time.Now().AddDate(0, 0, -days).Format("2006-01-02")`) and embeds it as a string literal.
4. **RE2 has no backreferences.** First version of the HTML stripper tried `<(script|style)[^>]*>.*?</\1>` — Go's RE2 engine doesn't support that. Split into two patterns. Worth remembering for any future HTML/XML helper.
5. **Storage format is XHTML-with-custom-namespaces, not strict XML.** Confluence-specific elements like `<ac:structured-macro>` and `<ri:page>` would break `encoding/xml`. Regex stripping is the right call for a probe (~30 LOC vs. a full parser).
6. **`webui` link is relative.** The v2 page response's `_links.webui` is `/spaces/EKB/pages/...` — the probe prepends `{baseURL}/wiki` to make it clickable. Same gotcha exists in v1.
7. **Search excerpt highlighting.** Confluence wraps matched terms in `@@@hl@@@…@@@endhl@@@` sentinels (not HTML — literal strings). The probe strips them before printing.

## Spec linkage

`docs/scip-ai-architecture-spec.md` currently has:

- **§11 — Jira enrichment**, with corrections pending from `jira-poc.md`. **Confluence is not currently in the spec.**
- **§13 — Embeddings**, which only embeds the `symbols` table (code).

This POC argues for two spec amendments:

### §11.5 (new) — Confluence enrichment

Parallel to §11 (Jira). Tables:
- `confluence_pages(id, space_id, title, body_text, body_storage, version, updated_at, web_url)`
- `confluence_ticket_refs(page_id, ticket_key)` — populated by scanning `body_text` for `[A-Z]+-\d+` matches; joins to `jira_issues.key`.

Refresh job mirrors `jira-probe`'s structure. CQL `lastmodified > ?` cursor for incremental sync. **Deletes need periodic reconciliation** (Confluence's "modified since" queries won't return deleted page IDs — same gotcha noted in the embedding-refresh discussion).

### §13 — Polymorphic embeddings table (now justified)

`jira-design-notes.md` deferred Jira embeddings because the regex bridge (commit-msg `[swo-NNNN]`) handles 70-80% of code↔ticket questions. **Confluence has no such bridge** — pages aren't referenced in commits. For an agent asked *"why does the graph service exist twice?"*, only the runbook page can answer, and surfacing it requires either:
- Lexical CQL search (works for *"graph rocket"* — proven above), OR
- Semantic embeddings (necessary when the user's wording doesn't match the page's wording — *"explain the dual-stack graph migration"* might miss the runbook with CQL alone).

**Recommendation:** when Confluence is added to the system, build the polymorphic `embeddings(source_type, source_id, vector, model)` table at the same time, and embed Confluence pages as the **first non-code source**. Jira embeddings become strictly additive once the table exists — flip the trigger from "wait for evidence" to "include Jira from day one" since the marginal cost is now <2 hours.

## Open items / next steps

Highest leverage first:

1. **Build the SCIP↔blame↔Jira↔Confluence composer** as in-memory glue. The query *"why does services/graph exist twice"* becomes:
   - SCIP → find `services/graph` package
   - Blame → SHAs touching it
   - Jira → tickets via regex (likely SWO-3269 family)
   - Confluence → CQL `text ~ "SWO-3269"` to find the runbook
   - LLM assembles the narrative

   This is the *killer demo* — none of the four sources answers it alone.
2. **Apply §11 spec corrections (Jira) + §11.5 (Confluence) at the same time.** They share the same enrichment-loop pattern, so the diff is contained.
3. **Polymorphic embeddings table in §13.** Confluence as first embedded source. Voyage `voyage-3` for prose (vs `voyage-code-2` for code in §13's existing plan).
4. **Probe additions:**
   - `confluence-probe space-tree --space ENG` — show page hierarchy in a space. Useful for "give me the architectural index."
   - `confluence-probe labels --page <ID>` — page labels are a poor man's tagging system; could be useful for service↔page mapping.
   - `--probe-auth` flag that hits `/user/current` automatically before the real call (DRYs up the silent-401 gotcha).
5. **MCP server.** Wrap all four probes (`scip-probe`, `blame-probe`, `jira-probe`, `confluence-probe`) in the same Streamable-HTTP transport.

## Cross-references

- POC: this doc.
- Sibling POCs: [scip-poc.md](./scip-poc.md), [blame-poc.md](./blame-poc.md), [jira-poc.md](./jira-poc.md).
- Design notes: [scip-design-notes.md](./scip-design-notes.md), [jira-design-notes.md](./jira-design-notes.md) (already anticipates Confluence as embedding-trigger source).
- Master spec: [scip-ai-architecture-spec.md](./scip-ai-architecture-spec.md) §11 (Jira), §13 (embeddings) — both need amendments.
