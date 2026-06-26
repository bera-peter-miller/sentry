# Vortex — demo handout & cheatsheet

**What it is.** A codebase-intelligence layer that pre-joins five authoritative sources (structural code analysis, git history, ticket system, internal docs, runtime APM) and exposes them to AI agents via a single MCP server. Reduces the tokens and round-trips an agent burns to answer *"why does this code exist."*

**Why now.** An agent asking *"why was this conditional added?"* today greps the repo, scrolls PR descriptions, hunts in Jira, jumps to Confluence, then opens Datadog. Each step costs context and tokens. Vortex pre-builds the joins so the answer lands in one tool call.

---

## The five sources

| Source | Answers | Join key to next |
|---|---|---|
| **SCIP** (Sourcegraph index) | structural: what calls what, what implements what | `file:line` → blame |
| **git blame** | ownership, recent activity, bus factor | commit msg `[swo-NNNN]` regex → Jira |
| **Jira** | intent: why was this work done, what bug drove it | ticket key refs in page body → Confluence |
| **Confluence** | architectural narrative: how services relate, migration plans | service name → Datadog |
| **Datadog APM** | runtime: who's actually calling this, fan-out, errors, latency | trace_id, service, operation → back to SCIP |

Each source is independently useful. The compounding value comes from joining them: *"who owns the callers of `IsTotalPop`, what tickets caused those lines, and what's its prod traffic look like?"* is unanswerable from any one source alone.

---

## What's shipped (May 2026)

Five standalone Go CLIs in `cmd/`, validated end-to-end against the rocket monorepo, beraai.atlassian.net, and Datadog US1.

```bash
# Structural — 64 MB SCIP index over rocket, queried in ms
./scip-probe stats   <index.scip>
./scip-probe callers <index.scip> <symbol-substring>

# Ownership / temporal — parallel git blame, no new deps
./blame-probe who    --repo <path> <subpath>     # top authors
./blame-probe recent --repo <path> <subpath>     # latest touches

# Intent — Atlassian Cloud REST v3, Basic Auth
./jira-probe search --limit N '<JQL>'            # flags BEFORE positional
./jira-probe issue  --comments N <KEY>

# Narrative — Confluence REST v1/v2, same token as Jira
./confluence-probe search --limit N '<CQL>'
./confluence-probe page   --body N <ID>

# Runtime — Datadog APM spans aggregation
./datadog-probe services [flags] '<DD spans query>'
./datadog-probe whoami
```

> **Flag-order gotcha:** Go's `flag` package stops parsing at the first non-flag arg. Always put `--flags` *before* the positional `<JQL>`/`<CQL>`/`<symbol>` arg. Workaround in place: `JIRA_USER` is in `.env` so it's picked up automatically for both Jira and Confluence.

---

# Demo narrative — 15 min

## 1. The framing (60s — no commands)

> *"Vortex is a codebase-intelligence layer. The thesis is simple: an AI agent asking 'why does this code exist' shouldn't have to grep, scroll through PR descriptions, hunt in Jira, jump to Confluence, and then open Datadog — burning tokens and context every step. We pre-join five authoritative sources into one MCP server so the agent gets the answer in one tool call.*
>
> *Five sources, one join key per pair:*
> - *SCIP — structural truth (what calls what). Joins to blame via `file:line`.*
> - *git blame — ownership & time. Joins to Jira via the `[swo-NNNN]` regex in commit messages.*
> - *Jira — intent / process. Joins to Confluence via ticket key references.*
> - *Confluence — architectural narrative (the why). Joins to Datadog via service name.*
> - *Datadog APM — runtime truth: traffic, fan-out, errors.*
>
> *Four POCs are in, all shipping as standalone CLI probes. Datadog is live via direct API calls. Today I'll show each source, then the joined demo, then where this lands."*

---

## 2. SCIP — structural (90s)

> *"SCIP is Sourcegraph's index format. `scip-go` ran over the rocket monorepo, produced a 64 MB `.scip`. We can ask it real questions in milliseconds."*

```bash
./scip-probe stats /Users/jamalcole/projects/rocket/backend.scip
./scip-probe callers /Users/jamalcole/projects/rocket/backend.scip IsTotalPop
```

Talking point while it runs: *"`IsTotalPop` is the symbol that showed up in a Jira comment — that's the bridge to source #3."*

---

## 3. Blame — ownership & time (60s)

```bash
./blame-probe who    --repo /Users/jamalcole/projects/rocket services/audiences
./blame-probe recent --repo /Users/jamalcole/projects/rocket --top 5 services/audiences
```

> *"Headline: Richard owns 85% of `services/audiences`. That's bus-factor signal in 240ms. The `recent` view is what an agent uses to ask 'what changed lately that could explain this regression'."*

---

## 4. Jira — intent (60s)

```bash
./jira-probe search --limit 5 'project = SWO AND text ~ "IsTotalPop"'
./jira-probe issue  --comments 2 SWO-3792
```

> *"Notice the Jira comment names `IsTotalPop()` — the exact symbol SCIP indexed. That's a concrete, deterministic code↔ticket link, not a similarity score."*

---

## 5. Confluence — architectural narrative (90s)

This is the punchline demo. Three commands to answer *"what's the difference between Graph Rocket and Graph Node?"* with zero prior knowledge:

```bash
./confluence-probe search --limit 5 'text ~ "graph rocket" AND type = page'
./confluence-probe page   --body 1200 1534722049
./jira-probe       issue  SWO-3269
```

> *"Page surfaces the SWO-3269 runbook — Node-to-Go migration of the graph service, actively cutting over behind LaunchDarkly flags. We just answered an architectural question by chaining Confluence → Jira in two probes. An engineer's first day on the team takes a week to learn this. The agent learns it in 4 seconds."*

Optional: drill into the actual work tracked under the epic:

```bash
./jira-probe search --limit 25 'parent = SWO-3269 ORDER BY updated DESC'
```

> *"25+ child tickets across SWO/ZAP/BOOM. The epic is a tracking shell; the real story is in the children."*

---

## 6. Datadog — runtime (90s)

> *"Confluence and Jira tell us what *should* be happening. Datadog tells us what *is* happening in prod, right now."*

### 6a. Rocket service catalog by 24h prod traffic

```bash
./datadog-probe services --limit 10 'service:rocket-* env:prod'
```

> *"Rocket isn't one service — it's eleven, each in production carrying real traffic. Datadog is the only source that knows the runtime topology."*

### 6b. The migration story, visible in prod traffic

```bash
./datadog-probe services --limit 10 --from now-7d 'service:*graph*'
```

> *"Confluence said the graph service is being migrated from Node to Go. Jira said 25 tickets are tracking it. Now look at production — `bera/graph-server` (Node) carries millions of spans/week. The Go service isn't registered as a distinct DD service yet. That's the cutover state, visible in runtime data."*

### 6c. Top operations on one service

```bash
./datadog-probe services --limit 10 --group-by '@http.url' \
  'service:rocket-brandscape-main operation_name:twirp.handler'
```

> *"Zoom into a single service — what endpoints are actually being called? That's the runtime view of the same Twirp methods SCIP indexes structurally. Same key — endpoint path — joinable both ways."*

### 6d. Tracing one operation end-to-end — GetAudiences data flow

> *"This is what 'pre-joined sources' actually buys you. Pick any operation — say, GetAudiences. In four queries we walk the whole stack: GraphQL frontend → Twirp handler → internal operations → DB queries. No code instrumentation beyond what dd-trace already does. The agent can do this without a human in the loop."*

**Step 1 — Inbound: what GraphQL operations touch audiences?**

```bash
./datadog-probe services --limit 10 --group-by 'resource_name' \
  'service:graphql env:prod resource_name:*udience*'
```

> *Expect to see `AudienceQuery.getAvailableAudiences`, `Query.audience`, `PaginatedAudiences.audiences` as the frontend resolvers, plus field-level resolvers like `Audience.id`/`Audience.label`.*

**Step 2 — Backend handler: which Twirp methods on the audiences service?**

```bash
./datadog-probe services --limit 10 --group-by '@http.url' \
  'service:rocket-audiences-main env:prod operation_name:twirp.handler'
```

> *Expect ~6 Twirp methods. Note the fan-out: GraphQL `getAvailableAudiences` (~84/24h) translates to Twirp `GetAvailableAudiences` (~892/24h) — ~10× ratio. Worth investigating, exactly like the GetBrands case.*

**Step 3 — Internal operations: what runs inside the handler?**

```bash
./datadog-probe services --limit 15 --group-by 'operation_name' \
  'service:rocket-audiences-main env:prod'
```

> *Expect a stack of span types: `twirp.handler` (1.4k) → `twirp.request` (2.9k, includes outbound calls) → `pgx.query` (2.7k) → `pgx.prepare` / `pgx.pool.acquire` / `pgx.connect`. Roughly ~2× DB queries per Twirp request, which tells you whether the service is DB-heavy or compute-heavy.*

**Step 4 — DB layer: what SQL does it actually run?**

```bash
./datadog-probe services --limit 5 --group-by '@db.statement' \
  'service:rocket-audiences-main env:prod operation_name:pgx.query'
```

> *Expect anonymized SQL — `SELECT … FROM sds.vw_my_audiences …`, joins on `subscriptions`, count queries on `my_audience_id`. This is the actual data shape the service moves. Now SCIP can be cross-referenced: which Go functions emit these queries? That's a future MCP tool call away.*

**Talking point to land it:**

> *"Four commands. Five layers — UI → GraphQL → Twirp → service internals → SQL. All from spans that dd-trace already collects, exposed through one probe with one flag (`--group-by`). Now imagine that as a single MCP tool: `trace_operation('GetAudiences')`. The agent gets all four layers in one call and synthesizes the answer to 'why is this slow' / 'what does this touch' / 'who depends on this' without us writing custom queries."*

---

### 6e. Tracing a second operation — GetBrands data flow

> *"Same four-step pattern, different function. `sample_observability.txt` in the vortex repo names exactly one Go function as our worked example:*
>
> ```go
> func (s *Service) GetBrands(ctx context.Context, req *brandscape.GetBrandsRequest) (res *brandscape.GetBrandsResponse, err error) {
> ```
>
> *That's a static signature with no runtime context. Here's what the same function looks like in production, right now."*

**Step 1 — Inbound: GraphQL operations touching brands**

```bash
./datadog-probe services --limit 10 --group-by 'resource_name' \
  'service:graphql env:prod resource_name:*rand*'
```

> *Expect field-level resolvers (`Brand.id`/`Brand.label`/`Brand.logo`, ~1.8k each over 24h) plus collection resolvers (`Query.brandscape`, `CategoryWithBrands.brands`). The 1.8k field hits divided by the ~128 `Query.brandscape` hits is your in-resolver fan-out signature.*

**Step 2 — Backend handler: which Twirp methods on brandscape?**

```bash
./datadog-probe services --limit 10 --group-by '@http.url' \
  'service:rocket-brandscape-main env:prod operation_name:twirp.handler'
```

> *Eight methods. `GetBrands` lands around ~290/24h. `Search`, `GetCollectionDates`, `ListBrandsets` are the other heavy hitters. Note: `GetBrands` calls / `Query.brandscape` calls is the documented fan-out — see §6f for the calculation.*

**Step 3 — Internal operations inside brandscape**

```bash
./datadog-probe services --limit 15 --group-by 'operation_name' \
  'service:rocket-brandscape-main env:prod'
```

> *Expect `twirp.handler` (~1.4k) → `pgx.query` (~1.9k). Roughly ~1.4× DB queries per request — less DB-heavy than audiences (~2×). Tells you brandscape's bottleneck is more likely compute/upstream than DB roundtrips.*

**Step 4 — DB layer: what SQL GetBrands and its siblings drive**

```bash
./datadog-probe services --limit 5 --group-by '@db.statement' \
  'service:rocket-brandscape-main env:prod operation_name:pgx.query'
```

> *Top queries: `dbo.countries` lookups, brand-category joins on `sbb`/`sbc`, study joins (`ds.study_id`), and the simple `SELECT id, label FROM dbo.brands WHERE id = ANY(?)` — the array-of-IDs shape that **proves the upstream is doing N×1 fetches**, not 1×N batched. That's the smoking gun for the fan-out documented in `docs/datadog-observability.md` §1.*

**Talking point to land it:**

> *"Five layers in four commands, starting from a function signature on disk. The GetBrands fan-out finding cost us a half-day of manual Datadog spelunking weeks ago. With Vortex, an agent asking 'is this function used efficiently?' walks this same path in one MCP call. The investigation that gave us the 7× number becomes table-stakes."*

---

### 6f. (Optional) GetBrands fan-out ratio — the punchline

Two raw-API calls until `datadog-probe` gets a `count` subcommand:

```bash
set -a && source .env && set +a
dd() { curl -s -X POST "https://api.datadoghq.com/api/v2/spans/analytics/aggregate" -H "Content-Type: application/json" -H "DD-API-KEY: $DATADOG_API_KEY" -H "DD-APPLICATION-KEY: $DATADOG_APPLICATION_KEY" -d "$1"; }
backend=$(dd '{"data":{"type":"aggregate_request","attributes":{"filter":{"query":"service:rocket-brandscape-main operation_name:twirp.handler @http.url:*GetBrands*","from":"now-7d","to":"now"},"compute":[{"type":"total","aggregation":"count"}]}}}' | jq '.data[].attributes.compute.c0')
graphql=$(dd  '{"data":{"type":"aggregate_request","attributes":{"filter":{"query":"service:graphql resource_name:BrandscapeQuery.brands","from":"now-7d","to":"now"},"compute":[{"type":"total","aggregation":"count"}]}}}' | jq '.data[].attributes.compute.c0')
echo "7-day GetBrands fan-out:"
echo "  GraphQL  BrandscapeQuery.brands : $graphql"
echo "  Backend  Twirp GetBrands        : $backend"
echo "  Ratio                           : $(echo "scale=2; $backend / $graphql" | bc)×"
```

> *"This is the kind of insight you only get when you join sources. SCIP says `GetBrands` exists. Datadog says it's called ~5× more often than its GraphQL frontend. That's a real fan-out and an actionable tech-debt finding — one we documented manually weeks ago in `docs/datadog-observability.md`. The agent should find it in one shot."*

---

## 7. Where this lands (60s — no commands, slide territory)

> *"Each source works in isolation today. The next two milestones turn them into a product:*
>
> *(a) **MCP server** — wrap all five probes as `query_symbols` / `find_callers` / `search_jira` / `search_confluence` / `service_traffic` tools. Claude Desktop and Claude Code talk to it over Streamable HTTP. One Go binary on Cloud Run. No Postgres in v1.*
>
> *(b) **Polymorphic embeddings** — Confluence has no commit-message bridge to code, so semantic search is the primary access pattern, not residual. We measured ~3× token reduction on the graph-rocket question alone (4,100 → 1,350 tokens). At our agent traffic, that pays for Voyage API in well under a month.*
>
> *Everything past that — LaunchDarkly flag coverage, Storybook visual mapping, DB migration awareness — is additive on the same join schema."*

---

# Backup commands for Q&A

| Question they might ask | Command |
|---|---|
| "How big is rocket actually?" | `./scip-probe stats /Users/jamalcole/projects/rocket/backend.scip` |
| "Bus factor across the whole repo?" | `./blame-probe who --repo /Users/jamalcole/projects/rocket .` |
| "What's the team working on this week?" | `./jira-probe recent --days 7` |
| "What docs changed lately?" | `./confluence-probe recent --days 14 --limit 10` |
| "Show me an epic's full scope of work" | `./jira-probe search --limit 25 'parent = SWO-3269 ORDER BY updated DESC'` |
| "Show how SCIP and blame compose" | `./scip-probe callers …IsTotalPop` → `./blame-probe file --repo …rocket <file from output>` |
| "Top ops on one service in prod" | `./datadog-probe services --limit 10 --group-by '@http.url' 'service:rocket-brandscape-main operation_name:twirp.handler'` |
| "Auth not working?" | `./confluence-probe whoami` or `./datadog-probe whoami` (Atlassian search returns 200 + empty on bad auth) |

---

# Two things to watch for live

1. **Flag order matters.** Every probe uses Go's `flag` package, which stops parsing at the first positional. Put `--flags` before the JQL/CQL/symbol arg or they'll be silently dropped. `JIRA_USER` is in `.env` so the demo commands above don't need `--user`.
2. **Atlassian auth gotcha.** Both Jira `/search/jql` and Confluence search return HTTP 200 with empty results on bad auth. If a probe returns nothing unexpectedly, run `./confluence-probe whoami` to sanity-check before debugging the query.
3. **Don't promise the MCP server today.** Probes are real and shipped; the server is the next milestone. Frame it as "next two weeks" if asked.

---

# Repo

`/Users/jamalcole/projects/vortex` · master spec at `docs/scip-ai-architecture-spec.md` · per-POC writeups at `docs/{scip,blame,jira,confluence}-poc.md` · DD analysis at `docs/datadog-observability.md` · probes built with `go build -o <name> ./cmd/<name>`.
