# Vortex

**Codebase intelligence and change-impact testing for AI agents.**

Vortex pre-joins five authoritative sources of truth about a codebase — structural code analysis, git history, ticket system, internal docs, and runtime APM — and exposes them to AI agents through a single MCP server. Instead of grepping repos, scrolling PRs, hunting in Jira, jumping to Confluence, and then opening Datadog (five context-switches and a heavy token bill), an agent gets the joined answer in one tool call.

The same joined graph doubles as a **change-impact testing framework**: pick a symbol, get its callers (SCIP) + owners (blame) + driving tickets (Jira) + architectural context (Confluence) + production traffic shape (Datadog), and use it to scope what a change can actually affect, what input shapes a test suite must cover, and which downstream systems will feel a regression.

---

## The problem

An AI agent asking *"why was this conditional added?"* or *"is it safe to rename this proto field?"* today has to:

1. Grep the repo for callers (structural).
2. `git blame` to see who last touched it and when (temporal).
3. Open Jira to find the ticket that drove the change (intent).
4. Open Confluence to read the architectural narrative (the *why*).
5. Open Datadog to confirm what is actually running in prod and at what volume (runtime).

Each step costs context and tokens. The signals only become useful when joined — *"who owns the callers of `IsTotalPop`, what tickets caused those lines, and what is its prod traffic shape?"* is unanswerable from any one source alone.

Vortex pre-builds those joins so an agent gets the synthesised answer in a single tool call.

## The five sources

| Source | Answers | Join key to next |
|---|---|---|
| **SCIP** (Sourcegraph index format) | Structural: what calls what, what implements what, where each symbol is defined | `file:line` → blame |
| **git blame** | Ownership, recent activity, bus factor across a directory tree | commit message ticket-key regex (`[swo-NNNN]`) → Jira |
| **Jira** | Intent: which ticket drove a change, what bug or feature explains the line | ticket key references in page body → Confluence |
| **Confluence** | Architectural narrative: how services relate, migration plans, runbooks | service name → Datadog |
| **Datadog APM** | Runtime truth: who's actually calling this in prod, fan-out, errors, latency | `trace_id`, `service`, `operation` → back to SCIP |

Each source is independently useful. The compounding value is in the joins.

## What's shipped (May 2026)

Five standalone Go CLIs in `cmd/`, all validated end-to-end against the rocket monorepo, `beraai.atlassian.net`, and Datadog US1. Each is a few hundred lines of stdlib Go — no heavy frameworks.

```bash
# Structural — 64 MB SCIP index over the rocket monorepo, queried in ms
./scip-probe stats   <index.scip>
./scip-probe callers <index.scip> <symbol-substring>

# Ownership / temporal — parallel git blame, no new dependencies
./blame-probe who    --repo <path> <subpath>       # top authors by line count
./blame-probe file   --repo <path> <subpath>       # per-file breakdown
./blame-probe recent --repo <path> <subpath>       # latest touches

# Intent — Atlassian Cloud REST v3 over Basic Auth
./jira-probe search  --limit N '<JQL>'             # flags BEFORE positional
./jira-probe issue   --comments N <KEY>
./jira-probe recent  --days N

# Narrative — Confluence REST v1/v2 (same Atlassian API token as Jira)
./confluence-probe search --limit N '<CQL>'
./confluence-probe page   --body N <ID>
./confluence-probe recent --days N
./confluence-probe whoami                          # auth probe

# Runtime — Datadog APM spans aggregation API
./datadog-probe services [flags] '<DD spans query>'
./datadog-probe whoami
```

Headline validations (full details in [`docs/`](./docs)):

- **SCIP** indexes the rocket monorepo (319 packages, 8,064 implementation relationships) in 6.7 s and answers "who calls X?" in under 100 ms.
- **blame** identifies that one engineer owns 84.9 % of `services/audiences` (9,136 lines, 54 files) in 243 ms.
- **Jira** finds `SWO-3792`, whose comments name the exact symbol `IsTotalPop()` that SCIP indexes — a deterministic code↔ticket bridge, not a similarity score.
- **Confluence** answers *"what's the difference between Graph Rocket and Graph Node?"* in four commands by surfacing the `SWO-3269` runbook documenting the active Node→Go migration.
- **Datadog** surfaces an existing tech-debt finding (`GetBrands` ~7× fan-out from one GraphQL field to backend Twirp) in a four-step trace walk that an agent can replay automatically.

## As a testing framework

The same joined graph that answers *"why does this code exist?"* answers *"what does a change to this code put at risk, and what does my test suite need to cover?"* That is the change-impact / lift-analysis testing surface.

Given a symbol or file, Vortex can produce in a single call:

- **Caller closure** (SCIP) — every direct and transitive caller of the symbol, so a refactor can be scoped precisely and a test plan can target every reachable code path.
- **Real input shapes** (Datadog) — the actual request payloads, SQL statements, and operation names that hit the symbol in prod, surfaced from APM spans. These become the named entries in a *data catalog* of test inputs, replacing the "one hardcoded production ID" pattern that brittles tests.
- **Owner & recency** (blame) — who last touched each caller and when, so test failures can be routed and stale assertions identified before they break a release.
- **Driving intent** (Jira) — the ticket that justified the original code, surfacing the *invariants* a test should assert against (the bug the ticket described should stay fixed).
- **Architectural constraints** (Confluence) — migration plans, feature flag gates, and proxy relationships that constrain what behaviour is correct in which environment.

Concrete shapes this takes:

- *"Generate a test plan for this PR."* — Diff → SCIP callers → real input shapes from Datadog → invariant suggestions from Jira tickets and Confluence runbooks.
- *"Why did this test start failing?"* — Test assertion vs. current DB state vs. Datadog evidence; surfaces seed-data drift (the assertion was right at write time; the data moved) vs. real regression.
- *"What downstream callers will this rename break?"* — SCIP closure + Datadog traffic weights, so the largest-blast-radius callers get tested first.
- *"Which feature flags gate this code path?"* — LaunchDarkly enrichment (roadmap) joins to SCIP, so an agent knows a test must enable `lp.allowRocketGraph` to exercise the path.

The testing-framework view is additive on the same join schema as the code-intelligence view — no separate data model. The corresponding rocket-side proposal that this complements is at `rocket/docs/proposals/lift-analysis-testing-methodology.md`.

## Repository layout

```
vortex/
├── cmd/
│   ├── scip-probe/        # SCIP index reader (structural)
│   ├── blame-probe/       # parallel git blame aggregator (ownership)
│   ├── jira-probe/        # Atlassian Cloud REST v3 client (intent)
│   ├── confluence-probe/  # Confluence REST v1/v2 client (narrative)
│   └── datadog-probe/     # Datadog APM spans aggregation (runtime)
├── docs/
│   ├── scip-ai-architecture-spec.md   # master architecture spec (v2)
│   ├── scip-poc.md                    # SCIP POC findings
│   ├── scip-design-notes.md           # SCIP conceptual notes
│   ├── blame-poc.md                   # git-blame POC findings
│   ├── jira-poc.md                    # Jira POC findings
│   ├── jira-design-notes.md           # Jira/embedding design decisions
│   ├── confluence-poc.md              # Confluence POC findings
│   ├── datadog-observability.md       # Datadog/Twirp tagging plan + GetBrands tech-debt
│   ├── vortex-demo-handout.md         # integrated 5-source demo cheatsheet
│   └── tech-debt.md                   # deferred fixes log
├── go.mod
└── README.md
```

## Quick start

Requires Go ≥ 1.25.

```bash
# Build all five probes
go build -o scip-probe       ./cmd/scip-probe
go build -o blame-probe      ./cmd/blame-probe
go build -o jira-probe       ./cmd/jira-probe
go build -o confluence-probe ./cmd/confluence-probe
go build -o datadog-probe    ./cmd/datadog-probe

# Generate a SCIP index for a Go repo (one-time per repo)
go install github.com/scip-code/scip-go/cmd/scip-go@latest
cd /path/to/your/go/repo && scip-go index \
    --module-path github.com/your-org/your-repo \
    --go-version go1.26 \
    --output backend.scip

# Try a structural query
./scip-probe stats /path/to/your/repo/backend.scip
./scip-probe callers /path/to/your/repo/backend.scip <SymbolName>
```

For the Atlassian and Datadog probes, drop credentials into a `.env` file in the working directory:

```
JIRA_USER=you@your-org.com
JIRA_API_KEY=<atlassian-token>
JIRA_URL=https://your-org.atlassian.net    # optional, defaults to beraai.atlassian.net
DATADOG_API_KEY=<dd-api-key>
DATADOG_APPLICATION_KEY=<dd-app-key>
```

Generate an Atlassian token at <https://id.atlassian.com/manage-profile/security/api-tokens>. The same token authorises both Jira and Confluence.

**Flag-order gotcha.** Every probe uses Go's stdlib `flag`, which stops parsing at the first positional argument. Always put `--flags` *before* the positional `<JQL>` / `<CQL>` / `<symbol>` / `<query>` argument. Tracked in [`docs/tech-debt.md`](./docs/tech-debt.md) §3.

## Roadmap

In rough priority order:

1. **MCP server** (~2 weeks). Wrap all five probes as MCP tools (`query_symbols`, `find_callers`, `search_jira`, `search_confluence`, `service_traffic`, …) on Streamable HTTP. Single Go binary on Cloud Run. Claude Desktop, Claude Code, and Cursor connect natively. No Postgres in v1 — probes stay in-process.
2. **Polymorphic embeddings** (~1 dev-day). `embeddings(source_type, source_id, vector, model)` backed by pgvector. Confluence first (no commit-message bridge to code, so semantic search is the primary access pattern). Measured ~3× token reduction on the graph-rocket question (4,100 → 1,350 tokens) — pays for the Voyage API in well under a month at expected agent traffic.
3. **Testing-framework tools.** `test_plan_for_change(diff)`, `input_shapes_for_symbol(symbol)`, `seed_drift_for_assertion(assertion)` — built on the joined graph as new MCP tools. Tracks the rocket lift-analysis proposal.
4. **LaunchDarkly enrichment** — `ld-find-code-refs` + LD API → `ld_flags` and `ld_flag_symbol_edges` tables. Answers "which code paths are only reachable when flag X is enabled?" and "which flags are live in prod but have no code references?"
5. **DB-migration awareness** — parse SQL migrations into a live schema snapshot; link Go struct fields → DB columns by tag and convention. Answers "what would break if I drop this column?"
6. **Storybook visual mapping** — Playwright screenshots of every story; vision model maps screenshot → React component. Answers "which component is in this screenshot?"

The full target architecture is in [`docs/scip-ai-architecture-spec.md`](./docs/scip-ai-architecture-spec.md).

## Documentation

| Document | What it covers |
|---|---|
| [`docs/scip-ai-architecture-spec.md`](./docs/scip-ai-architecture-spec.md) | Master architecture spec (v2). Postgres schema, MCP server design, enrichment cadences, deployment model. |
| [`docs/scip-poc.md`](./docs/scip-poc.md) | SCIP indexer POC findings against rocket; install-path corrections. |
| [`docs/scip-design-notes.md`](./docs/scip-design-notes.md) | Conceptual notes on what SCIP can and can't tell you. |
| [`docs/blame-poc.md`](./docs/blame-poc.md) | git-blame aggregator POC; ownership numbers; identity-resolution caveat. |
| [`docs/jira-poc.md`](./docs/jira-poc.md) | Jira probe POC; `/search/jql` endpoint move; ADF flattening; auth gotcha. |
| [`docs/jira-design-notes.md`](./docs/jira-design-notes.md) | Why embeddings are critical-path for sources without a commit-message bridge. |
| [`docs/confluence-poc.md`](./docs/confluence-poc.md) | Confluence probe POC; the graph-rocket vs graph-node finding. |
| [`docs/datadog-observability.md`](./docs/datadog-observability.md) | Twirp span-tagging plan; `GetBrands` ~7× fan-out tech debt; env-distinguishability across rocket services. |
| [`docs/vortex-demo-handout.md`](./docs/vortex-demo-handout.md) | Integrated five-source demo script: 15-minute narrative + copy-paste commands. |
| [`docs/tech-debt.md`](./docs/tech-debt.md) | Deferred fixes log: credential-leak patch, flag-order UX, missing probe subcommands. |

## Status

POCs complete for all five sources. MCP server is the next milestone — no `cmd/mcp-server/` yet. Until that ships, the value is in the probes as standalone CLIs plus the joined-source demo narrative. See `docs/tech-debt.md` for known issues.
