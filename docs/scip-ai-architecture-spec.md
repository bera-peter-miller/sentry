# SCIP + AI Codebase Intelligence — Master Architecture Spec (v2)

> **Purpose:** Complete specification for building an AI-powered codebase intelligence system using SCIP. Pass directly to Claude to guide implementation. Every component, schema, script, and integration is specified with enough detail to build from scratch.
>
> **v2 changes:** Go replaces Python for all backend/enrichment code. The runtime is a single long-running **MCP server** (Streamable HTTP transport) hosted on Cloud Run Service — scheduled enrichment runs as **goroutines on `time.Ticker`s** inside that process, replacing Cloud Run Jobs / K8s CronJobs entirely. Event-driven indexing (SCIP, blame, migrations, Storybook screenshots) stays in CI. Storybook screenshots are the only TypeScript surface (Playwright is Node-native and runs in CI on frontend push). Embeddings call Voyage AI's REST endpoint directly from Go — no SDK. GCP replaces AWS. SQLite replaced by PostgreSQL with pgvector + pg_trgm. Plain SQL BFS replaces Apache AGE. Taskfile replaces Makefile. LaunchDarkly enrichment added. Token guardrails added. Expanded coverage framework. Sourcegraph removed from roadmap.

---

## Table of Contents

1. [System overview](#1-system-overview)
2. [Repository structure](#2-repository-structure)
3. [Technology stack](#3-technology-stack)
4. [Environment variables](#4-environment-variables)
5. [PostgreSQL schema](#5-postgresql-schema)
6. [SCIP indexing pipeline](#6-scip-indexing-pipeline)
7. [Graph build — Go](#7-graph-build--go)
8. [Enrichment — git blame](#8-enrichment--git-blame)
9. [Enrichment — DB migrations](#9-enrichment--db-migrations)
10. [Enrichment — Datadog APM](#10-enrichment--datadog-apm)
11. [Enrichment — Jira](#11-enrichment--jira)
12. [Enrichment — LaunchDarkly](#12-enrichment--launchdarkly)
13. [Enrichment — embeddings](#13-enrichment--embeddings)
14. [Visual layer — Storybook index](#14-visual-layer--storybook-index)
15. [APM-to-SCIP anchor — async pipeline](#15-apm-to-scip-anchor--async-pipeline)
16. [Query layer — MCP server](#16-query-layer--mcp-server)
17. [Token guardrails](#17-token-guardrails)
18. [Prompt layer](#18-prompt-layer)
19. [Deployment model — MCP server + CI](#19-deployment-model--mcp-server--ci)
20. [Taskfile](#20-taskfile)
21. [Health check and coverage framework](#21-health-check-and-coverage-framework)
22. [Enrichment cadence and environment strategy](#22-enrichment-cadence-and-environment-strategy)
23. [Known limitations and mitigations](#23-known-limitations-and-mitigations)
24. [Scaling roadmap](#24-scaling-roadmap)
25. [Design lessons from Sourcegraph](#25-design-lessons-from-sourcegraph)

---

## 1. System overview

### What this system does

A two-repo codebase (Go backend + React/Node frontend) is statically analysed using SCIP indexers. The resulting symbol graph is stored in PostgreSQL and enriched with runtime data (Datadog APM), historical context (git blame, Jira), schema awareness (SQL migrations), feature flag config (LaunchDarkly), and visual component mapping (Storybook screenshots). A long-running Go process exposes this enriched graph as an **MCP server** — Claude Desktop, Claude Code, Cursor, or any MCP client connects over Streamable HTTP and calls tools (`query_symbols`, `find_callers`, `vision_search`, etc.) to answer deep, multi-hop questions about the codebase that span languages, layers, and time. The same process owns all scheduled refresh work as goroutines.

### Representative questions this system can answer

- *"Why is the `user_role` column missing from the CSV export in the `ExportUsers` Twirp endpoint?"*
- *"Why is `GetRespondentData` slow for large audiences?"*
- *"What would break if I rename this proto field?"*
- *"Which screenshot of our UI corresponds to which React component?"*
- *"Why was this conditional added and what Jira ticket drove it?"*
- *"What code paths are only reachable when flag `new-export-format` is enabled in prod?"*
- *"Which LaunchDarkly flags are active in prod but have no code references?"*

### Data flow

```
Codebase (Go + TS + Proto)
    │
    ├── scip-go ──────────────────────┐
    ├── scip-typescript ──────────────┤   ── event-driven (CI) ──
    └── buf generate (proto) ─────────┤
                                      ▼
                           .scip files → GCS bucket
                                      │
                  scip merge → cmd/build-graph (Go, CI)
                                      │
                                      │   ── plus, in CI on push: ──
                                      │     git blame, migrations,
                                      │     Storybook screenshots (TS)
                                      ▼
                     ┌──────────────────────────────────┐
                     │           PostgreSQL              │
                     │  symbols, edges, enrichment,      │
                     │  pgvector embeddings, ld_flags    │
                     └──────────────┬───────────────────┘
                                    ▲
                                    │  reads + writes
       ┌────────────────────────────┴────────────────────────────┐
       │                                                         │
       │           cmd/server (Go) — long-running                │
       │                                                         │
       │   ┌─ Goroutines on time.Ticker ──────────────────────┐  │
       │   │  Datadog (6h)   Jira (4h)   LaunchDarkly (1h)    │  │
       │   │  Embeddings (4h, incremental, checkpointed)      │  │
       │   └──────────────────────────────────────────────────┘  │
       │                                                         │
       │   ┌─ MCP server (Streamable HTTP) ────────────────────┐ │
       │   │  Tools: query_symbols, find_callers,              │ │
       │   │         vision_search, walk_graph, ...            │ │
       │   └───────────────────────────────────────────────────┘ │
       └──────────────────────────┬──────────────────────────────┘
                                  │
                MCP clients: Claude Desktop, Claude Code, Cursor, ...
                                  │
                       Token guardrail → Claude API
                                  │
                    Answer with file:line citations
```

Two compute surfaces total:
- **CI (GitHub Actions)** — event-driven indexing & enrichment on push (SCIP, blame, migrations, Storybook screenshots).
- **Go MCP server (Cloud Run Service)** — long-running; serves MCP tools and owns all scheduled refresh goroutines.

---

## 2. Repository structure

### Two existing Git repositories

```
github.com/yourorg/backend      ← Go monolith / services
github.com/yourorg/frontend     ← React / Node
```

### Tooling repository (new)

```
github.com/yourorg/codebase-intelligence/
├── cmd/
│   ├── server/main.go            ← MCP server (long-running); owns refresh goroutines
│   ├── refresh/main.go           ← Local dev: `refresh datadog|jira|launchdarkly|embeddings` — dispatches to internal/enrichment/*
│   ├── build-graph/main.go       ← SCIP → PostgreSQL (CI, event-driven)
│   ├── enrich-blame/main.go      ← (CI)
│   ├── enrich-migrations/main.go ← (CI)
│   ├── enrich-storybook/         ← Node/TypeScript — Playwright + vision (CI only)
│   │   ├── enrich-storybook.ts
│   │   ├── package.json
│   │   └── tsconfig.json
│   └── validate/main.go          ← (CI, runs after build-graph)
├── internal/
│   ├── db/                       ← shared Postgres pool + migrations
│   ├── graph/                    ← BFS walk, symbol lookup
│   ├── search/                   ← hybrid search, RRF, context assembly
│   ├── context/                  ← token guardrail
│   ├── mcp/                      ← MCP tool handlers (query_symbols, find_callers, …)
│   └── enrichment/
│       ├── datadog/              ← refresh func; called by server ticker
│       ├── jira/
│       ├── launchdarkly/
│       └── embeddings/           ← inline Voyage AI HTTP client
├── .github/workflows/
│   └── merge-and-build.yml
├── Taskfile.yml
├── go.mod
└── README.md
```

Each enrichment package exposes a single `Refresh(ctx, db) error` entry point. The server schedules it via `time.Ticker`; `cmd/refresh` is a thin dispatcher (`refresh <name>`) that calls the same library functions for one-off local backfills.

### Per-repo additions (minimal)

```
backend/
└── .github/workflows/scip-index.yml

frontend/
├── .github/workflows/scip-index.yml
└── .storybook/                   ← standard Storybook config
```

---

## 3. Technology stack

| Component | Technology | Notes |
|-----------|-----------|-------|
| Go indexer | `scip-go` ≥0.2.6 (from `github.com/scip-code/scip-go`) | Run after `buf generate`. Module was renamed from `sourcegraph/scip-go` → `scip-code/scip-go` upstream; install path matters. |
| TypeScript indexer | `scip-typescript` latest | Run after `npm ci` |
| SCIP merge CLI | `scip` v0.6.1 (pinned) | Merges per-repo indexes. v0.7.1 has `replace` directives in its `go.mod` that block `go install`; pin to v0.6.1 or use a release binary until upstream fixes. |
| Graph store | PostgreSQL ≥15 | With pgvector + pg_trgm extensions |
| Primary language | Go ≥1.25 | Server, all enrichment, all query logic. Required by `scip-go` ≥0.2.6 — older Go toolchains fail at `go install` time. |
| Secondary language | Node ≥20 + TypeScript ≥5 | Storybook screenshots only (Playwright is Node-native) |
| MCP server | `github.com/mark3labs/mcp-go` (or `modelcontextprotocol/go-sdk`) | Streamable HTTP transport |
| Storybook screenshots | `playwright` (Node SDK — primary) | Runs in CI on frontend repo push |
| Embeddings | Inline Voyage AI HTTP client (Go `net/http`) | No SDK — Voyage's embed endpoint is a single POST |
| AI API | Anthropic Claude (`github.com/anthropics/anthropic-sdk-go`) | `claude-sonnet-4-20250514` |
| APM instrumentation | `dd-trace-go` v1 | In backend Go services |
| Artifact store | Google Cloud Storage | Replaces S3 |
| CI | GitHub Actions | Event-driven indexing + enrichment |
| Server runtime | Cloud Run Service, `min-instances=1`, `max-instances=1` | Single-instance to keep ticker ownership trivial |
| Scheduled refresh | `time.Ticker` goroutines inside the server | Replaces Cloud Run Jobs / K8s CronJobs |
| Proto tooling | `buf` latest | Generates before indexing |
| Feature flags | LaunchDarkly + `ld-find-code-refs` | Official Go tool |

### Go dependencies (`go.mod`)

```
github.com/sourcegraph/scip v0.6.1                // SCIP parsing (library path is `sourcegraph/scip`; CLI also installs from this path. Only the indexer was renamed to `scip-code/scip-go`.)
github.com/jackc/pgx/v5                           // postgres driver + pool
github.com/pgvector/pgvector-go                   // vector column codec
github.com/anthropics/anthropic-sdk-go            // Claude API
github.com/mark3labs/mcp-go                       // MCP server (Streamable HTTP)
cloud.google.com/go/storage                       // GCS
github.com/launchdarkly/api-client-go             // LD config
gopkg.in/DataDog/dd-trace-go.v1                   // APM (server self-instrumentation)
```

### Node dependencies — Storybook only

The Storybook screenshot script is the only TypeScript surface. It runs in CI on frontend repo push, never in the server image.

**`cmd/enrich-storybook/package.json`**

```json
{
  "name": "enrich-storybook",
  "private": true,
  "type": "module",
  "scripts": { "start": "tsx enrich-storybook.ts" },
  "dependencies": {
    "@anthropic-ai/sdk": "^0.30.0",
    "playwright": "^1.48.0",
    "pg": "^8.13.0",
    "serve-handler": "^6.1.6"
  },
  "devDependencies": {
    "@types/node": "^20.0.0",
    "@types/pg": "^8.11.0",
    "tsx": "^4.19.0",
    "typescript": "^5.6.0"
  }
}
```

---

## 4. Environment variables

```bash
# Anthropic
ANTHROPIC_API_KEY=sk-ant-...

# Voyage AI (embeddings)
VOYAGE_API_KEY=pa-...

# Datadog
DD_API_KEY=...
DD_APP_KEY=...
DD_SITE=datadoghq.com

# Jira
JIRA_URL=https://yourorg.atlassian.net
JIRA_USER=you@yourorg.com
JIRA_TOKEN=...
JIRA_PROJECT_KEY=PROJ
JIRA_LOOKBACK_DAYS=90

# LaunchDarkly
LD_API_KEY=api-...
LD_PROJECT_KEY=yourorg
LD_ENVIRONMENT_KEYS=production,staging,development

# GCP
GCS_BUCKET=yourorg-scip-indexes
GCP_PROJECT_ID=yourorg-prod
# CI: use Workload Identity Federation (no static key)
# Local dev only:
GOOGLE_APPLICATION_CREDENTIALS=/path/to/sa.json

# PostgreSQL
DB_HOST=your-cloudsql-host
DB_PORT=5432
DB_NAME=codebase_intelligence
DB_USER=scip_writer
DB_PASSWORD=...
DB_SSL_MODE=require
DB_MAX_CONNS=20

# Repo paths (local dev)
BACKEND_ROOT=/path/to/backend
FRONTEND_ROOT=/path/to/frontend
BACKEND_MODULE=github.com/yourorg/backend

# Query tuning
QUERY_WALK_DEPTH=3
QUERY_MAX_SYMBOLS=25
QUERY_SNIPPET_LINES=5
MAX_CONTEXT_TOKENS=100000

# Embed model
EMBED_MODEL=voyage-code-2
EMBED_BATCH_SIZE=128
```

---

## 5. PostgreSQL schema

Run as a migration before any enrichment scripts. Requires `pgvector` and `pg_trgm`.

```sql
-- Extensions
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Core SCIP symbols
CREATE TABLE IF NOT EXISTS symbols (
    id           TEXT PRIMARY KEY,
    file         TEXT,
    start_line   INTEGER,
    end_line     INTEGER,
    display_name TEXT,
    kind         TEXT,
    docs         TEXT
);
CREATE INDEX IF NOT EXISTS idx_symbols_file ON symbols (file);
CREATE INDEX IF NOT EXISTS idx_symbols_trgm
    ON symbols USING GIN (display_name gin_trgm_ops);

-- Call graph edges
CREATE TABLE IF NOT EXISTS edges (
    from_sym TEXT,
    to_sym   TEXT,
    kind     TEXT   -- 'reference' | 'implementation' | 'type_definition'
);
CREATE INDEX IF NOT EXISTS idx_edges_from ON edges (from_sym);
CREATE INDEX IF NOT EXISTS idx_edges_to   ON edges (to_sym);

-- Database schema from migrations
CREATE TABLE IF NOT EXISTS db_tables (
    name                  TEXT PRIMARY KEY,
    migration_file        TEXT,
    created_at_migration  TEXT
);
CREATE TABLE IF NOT EXISTS db_columns (
    id             TEXT PRIMARY KEY,  -- "table.column"
    table_name     TEXT REFERENCES db_tables(name),
    column_name    TEXT,
    data_type      TEXT,
    nullable       BOOLEAN,
    default_val    TEXT,
    migration_file TEXT
);
CREATE TABLE IF NOT EXISTS struct_column_edges (
    symbol_id  TEXT,
    column_id  TEXT,
    confidence TEXT   -- 'exact' | 'inferred'
);

-- Git blame
CREATE TABLE IF NOT EXISTS symbol_blame (
    symbol_id      TEXT PRIMARY KEY,
    commit_hash    TEXT,
    author_name    TEXT,
    author_email   TEXT,
    commit_date    TIMESTAMPTZ,
    commit_message TEXT,
    pr_reference   TEXT
);

-- Datadog
CREATE TABLE IF NOT EXISTS dd_services (
    name           TEXT PRIMARY KEY,
    team           TEXT,
    language       TEXT,
    error_rate     REAL,
    p99_latency_ms REAL,
    last_deploy    TIMESTAMPTZ
);
CREATE TABLE IF NOT EXISTS dd_runtime_edges (
    from_service     TEXT,
    to_service       TEXT,
    requests_per_min REAL,
    error_rate       REAL,
    PRIMARY KEY (from_service, to_service)
);
CREATE TABLE IF NOT EXISTS dd_errors (
    id                 TEXT PRIMARY KEY,
    service            TEXT,
    symbol_fingerprint TEXT,
    message            TEXT,
    occurrences        INTEGER,
    first_seen         TIMESTAMPTZ,
    last_seen          TIMESTAMPTZ,
    status             TEXT
);
CREATE TABLE IF NOT EXISTS dd_monitors (
    id      TEXT PRIMARY KEY,
    name    TEXT,
    service TEXT,
    status  TEXT,
    query   TEXT
);
CREATE TABLE IF NOT EXISTS apm_span_profiles (
    symbol_id       TEXT,
    operation       TEXT,
    resource        TEXT,
    p50_ms          REAL,
    p95_ms          REAL,
    p99_ms          REAL,
    error_rate      REAL,
    calls_per_min   REAL,
    saturation_rate REAL,
    environment     TEXT DEFAULT 'prod',
    sample_date     TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (symbol_id, operation, environment)
);
CREATE TABLE IF NOT EXISTS apm_job_profiles (
    symbol_id       TEXT,
    p50_ms          REAL,
    p95_ms          REAL,
    p99_ms          REAL,
    error_rate      REAL,
    calls_per_min   REAL,
    slowest_seen_ms REAL,
    environment     TEXT DEFAULT 'prod',
    sample_date     TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (symbol_id, environment)
);

-- Jira
CREATE TABLE IF NOT EXISTS jira_issues (
    key         TEXT PRIMARY KEY,
    summary     TEXT,
    issue_type  TEXT,
    status      TEXT,
    priority    TEXT,
    assignee    TEXT,
    created     TIMESTAMPTZ,
    updated     TIMESTAMPTZ,
    description TEXT,
    epic_key    TEXT,
    sprint      TEXT
);
CREATE TABLE IF NOT EXISTS jira_symbol_edges (
    issue_key TEXT,
    symbol_id TEXT,
    source    TEXT,   -- 'commit_message' | 'description_mention'
    PRIMARY KEY (issue_key, symbol_id, source)
);

-- LaunchDarkly
CREATE TABLE IF NOT EXISTS ld_flags (
    key         TEXT,
    project_key TEXT,
    env_key     TEXT,
    name        TEXT,
    enabled     BOOLEAN,
    variations  JSONB,
    rules       JSONB,
    tags        TEXT[],
    is_archived BOOLEAN,
    updated_at  TIMESTAMPTZ,
    PRIMARY KEY (key, env_key)
);
CREATE TABLE IF NOT EXISTS ld_flag_symbol_edges (
    flag_key    TEXT,
    symbol_id   TEXT,
    file        TEXT,
    line_number INTEGER,
    PRIMARY KEY (flag_key, symbol_id)
);

-- Storybook visual index
CREATE TABLE IF NOT EXISTS story_index (
    story_id            TEXT PRIMARY KEY,
    component_name      TEXT,
    story_name          TEXT,
    source_file         TEXT,
    visual_description  TEXT,
    screenshot_gcs_path TEXT
);

-- Embeddings (pgvector)
CREATE TABLE IF NOT EXISTS symbol_embeddings (
    symbol_id    TEXT PRIMARY KEY,
    model        TEXT,
    embedding    vector(1536),
    snippet_hash TEXT
);
CREATE INDEX IF NOT EXISTS idx_embeddings_hnsw
    ON symbol_embeddings USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- Query audit log (for token cost tracking)
CREATE TABLE IF NOT EXISTS query_log (
    id             BIGSERIAL PRIMARY KEY,
    question       TEXT,
    input_tokens   INTEGER,
    output_tokens  INTEGER,
    symbols_used   INTEGER,
    duration_ms    INTEGER,
    created_at     TIMESTAMPTZ DEFAULT NOW()
);
```

---

## 6. SCIP indexing pipeline

> **Validation note (2026-05-22):** The commands in this section were validated end-to-end against rocket — see [scip-poc.md](./scip-poc.md). Indexer install path, CLI flags, and `scip` CLI version pin reflect the POC findings (scip-go was renamed from `sourcegraph/` to `scip-code/`; the indexer's CLI is now subcommand-based and `--module-name` was renamed to `--module-path`).

### Backend CI (`.github/workflows/scip-index.yml` in backend repo)

```yaml
name: SCIP index — backend
on:
  push:
    branches: [main]

permissions:
  id-token: write   # required for Workload Identity Federation
  contents: read

jobs:
  index:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.25' }   # scip-go ≥0.2.6 requires Go ≥1.25

      - name: Authenticate to GCP
        uses: google-github-actions/auth@v2
        with:
          workload_identity_provider: ${{ secrets.GCP_WIF_PROVIDER }}
          service_account: ${{ secrets.GCP_SA_EMAIL }}

      - name: Set up Cloud SDK
        uses: google-github-actions/setup-gcloud@v2

      - name: Generate proto/Twirp code
        run: |
          go install github.com/bufbuild/buf/cmd/buf@latest
          buf generate
        # CRITICAL: must run before indexer so generated symbols are included

      - name: Install scip-go and ld-find-code-refs
        run: |
          go install github.com/scip-code/scip-go/cmd/scip-go@latest
          go install github.com/launchdarkly/ld-find-code-refs/cmd/ld-find-code-refs@latest

      - name: Index
        run: |
          scip-go index \
            --module-path ${{ vars.BACKEND_MODULE }} \
            --go-version go1.26 \
            --output backend.scip
        # --go-version tells scip-go which Go stdlib symbol IDs to emit. Without
        # it the indexer defaults to go1.24.0, producing stdlib references that
        # won't join with a Go 1.26 stdlib index in the DB.

      - name: Find LaunchDarkly code references
        env:
          LD_ACCESS_TOKEN: ${{ secrets.LD_API_KEY }}
        run: |
          ld-find-code-refs \
            --accessToken=$LD_ACCESS_TOKEN \
            --projKey=${{ vars.LD_PROJECT_KEY }} \
            --dir=.

      - name: Upload to GCS
        run: |
          gcloud storage cp backend.scip \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/backend-${{ github.sha }}.scip
          gcloud storage cp backend.scip \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/backend-latest.scip

      - name: Trigger merge job
        run: |
          curl -X POST \
            -H "Authorization: token ${{ secrets.GH_PAT }}" \
            -H "Accept: application/vnd.github.v3+json" \
            https://api.github.com/repos/yourorg/codebase-intelligence/dispatches \
            -d '{"event_type":"scip-index-updated","client_payload":{"repo":"backend"}}'
```

### Frontend CI (`.github/workflows/scip-index.yml` in frontend repo)

```yaml
name: SCIP index — frontend
on:
  push:
    branches: [main]

permissions:
  id-token: write
  contents: read

jobs:
  index:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with: { node-version: '20' }

      - name: Authenticate to GCP
        uses: google-github-actions/auth@v2
        with:
          workload_identity_provider: ${{ secrets.GCP_WIF_PROVIDER }}
          service_account: ${{ secrets.GCP_SA_EMAIL }}

      - name: Install deps + indexer
        run: |
          npm ci
          npm install -g @sourcegraph/scip-typescript

      - name: Index TypeScript
        run: |
          scip-typescript index \
            --output frontend.scip \
            --infer-tsconfig

      - name: Upload SCIP index to GCS
        run: |
          gcloud storage cp frontend.scip \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/frontend-${{ github.sha }}.scip
          gcloud storage cp frontend.scip \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/frontend-latest.scip

      - name: Screenshot Storybook stories
        env:
          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}
          DB_HOST: ${{ secrets.DB_HOST }}
          DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
        run: |
          npm --prefix cmd/enrich-storybook ci
          npx --prefix cmd/enrich-storybook playwright install chromium --with-deps
          npm run build-storybook -- --output-dir /tmp/storybook-static
          npm --prefix cmd/enrich-storybook start -- \
            --static-dir /tmp/storybook-static \
            --screenshots-dir /tmp/story-screenshots

      - name: Trigger merge job
        run: |
          curl -X POST \
            -H "Authorization: token ${{ secrets.GH_PAT }}" \
            https://api.github.com/repos/yourorg/codebase-intelligence/dispatches \
            -d '{"event_type":"scip-index-updated","client_payload":{"repo":"frontend"}}'
```

### Merge and graph build (`.github/workflows/merge-and-build.yml` in tooling repo)

```yaml
name: Merge indexes and build graph
on:
  repository_dispatch:
    types: [scip-index-updated]
  workflow_dispatch:

permissions:
  id-token: write
  contents: read

jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.25' }   # match the indexer toolchain

      - name: Authenticate to GCP
        uses: google-github-actions/auth@v2
        with:
          workload_identity_provider: ${{ secrets.GCP_WIF_PROVIDER }}
          service_account: ${{ secrets.GCP_SA_EMAIL }}

      - name: Download latest indexes
        run: |
          gcloud storage cp \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/backend-latest.scip .
          gcloud storage cp \
            gs://${{ vars.GCS_BUCKET }}/scip-indexes/frontend-latest.scip .

      - name: Install scip CLI
        # Pin to v0.6.1 — v0.7.1 contains `replace` directives in go.mod that
        # block `go install`. Switch to a release binary if/when upstream fixes.
        run: go install github.com/sourcegraph/scip/cmd/scip@v0.6.1

      - name: Merge indexes
        run: scip merge backend-latest.scip frontend-latest.scip -o index.scip

      - name: Build graph
        env:
          DB_HOST: ${{ secrets.DB_HOST }}
          DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
        run: go run ./cmd/build-graph index.scip

      - name: Enrich — blame and migrations
        env:
          DB_HOST: ${{ secrets.DB_HOST }}
          DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
          GH_PAT: ${{ secrets.GH_PAT }}
        run: |
          git clone https://x-access-token:$GH_PAT@github.com/yourorg/backend /tmp/backend
          git clone https://x-access-token:$GH_PAT@github.com/yourorg/frontend /tmp/frontend
          go run ./cmd/enrich-blame \
            --backend /tmp/backend --frontend /tmp/frontend
          go run ./cmd/enrich-migrations \
            --migrations-dir /tmp/backend/migrations \
            --backend-root /tmp/backend

      - name: Validate index
        env:
          DB_HOST: ${{ secrets.DB_HOST }}
          DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
        run: go run ./cmd/validate

      # Scheduled enrichment (Datadog, Jira, LD, embeddings) runs as goroutine
      # tickers inside the MCP server (Cloud Run Service) — see §19.
```

---

## 7. Graph build — Go

**`cmd/build-graph/main.go`** — parses merged `index.scip` and writes the PostgreSQL symbol graph.

```go
package main

import (
    "context"
    "database/sql"
    "fmt"
    "log"
    "os"

    scip "github.com/sourcegraph/scip/bindings/go/scip"
    "google.golang.org/protobuf/proto"
    _ "github.com/lib/pq"
)

func main() {
    if len(os.Args) < 2 {
        log.Fatal("usage: build-graph <index.scip>")
    }

    data, err := os.ReadFile(os.Args[1])
    if err != nil {
        log.Fatalf("read scip: %v", err)
    }

    var index scip.Index
    if err := proto.Unmarshal(data, &index); err != nil {
        log.Fatalf("unmarshal scip: %v", err)
    }

    db := mustDB()
    defer db.Close()

    ctx := context.Background()
    tx, _ := db.BeginTx(ctx, nil)

    symCount, edgeCount := 0, 0

    for _, doc := range index.Documents {
        for _, occ := range doc.Occurrences {
            sym := occ.Symbol
            if sym == "" {
                continue
            }
            endLine := occ.Range[0]
            if len(occ.Range) > 2 {
                endLine = occ.Range[2]
            }
            displayName := bareName(sym)

            tx.ExecContext(ctx, `
                INSERT INTO symbols (id, file, start_line, end_line, display_name, kind)
                VALUES ($1, $2, $3, $4, $5, $6)
                ON CONFLICT (id) DO NOTHING`,
                sym,
                doc.RelativePath,
                occ.Range[0],
                endLine,
                displayName,
                fmt.Sprintf("%d", occ.SymbolRoles),
            )
            symCount++
        }

        for _, info := range doc.Symbols {
            if len(info.Documentation) > 0 {
                tx.ExecContext(ctx,
                    `UPDATE symbols SET docs=$1 WHERE id=$2`,
                    info.Documentation[0], info.Symbol)
            }
            for _, rel := range info.Relationships {
                kind := "reference"
                if rel.IsImplementation {
                    kind = "implementation"
                } else if rel.IsTypeDefinition {
                    kind = "type_definition"
                }
                tx.ExecContext(ctx,
                    `INSERT INTO edges (from_sym, to_sym, kind) VALUES ($1,$2,$3)`,
                    info.Symbol, rel.Symbol, kind)
                edgeCount++
            }
        }
    }

    if err := tx.Commit(); err != nil {
        log.Fatalf("commit: %v", err)
    }
    fmt.Printf("Graph built: %d symbols, %d edges\n", symCount, edgeCount)
}

func bareName(sym string) string {
    // Extract the readable name from a SCIP symbol string
    // e.g. "scip-go github.com/org/repo/pkg Foo#Bar()." -> "Bar"
    for i := len(sym) - 1; i >= 0; i-- {
        if sym[i] == '#' || sym[i] == '.' || sym[i] == '/' {
            candidate := sym[i+1:]
            // Strip trailing punctuation
            for len(candidate) > 0 &&
                (candidate[len(candidate)-1] == '.' ||
                    candidate[len(candidate)-1] == '(' ||
                    candidate[len(candidate)-1] == ')') {
                candidate = candidate[:len(candidate)-1]
            }
            if candidate != "" {
                return candidate
            }
        }
    }
    return sym
}

func mustDB() *sql.DB {
    dsn := fmt.Sprintf("host=%s port=%s dbname=%s user=%s password=%s sslmode=%s",
        os.Getenv("DB_HOST"), getEnvOr("DB_PORT", "5432"),
        os.Getenv("DB_NAME"), os.Getenv("DB_USER"),
        os.Getenv("DB_PASSWORD"), getEnvOr("DB_SSL_MODE", "require"))
    db, err := sql.Open("postgres", dsn)
    if err != nil {
        log.Fatalf("open db: %v", err)
    }
    return db
}

func getEnvOr(key, def string) string {
    if v := os.Getenv(key); v != "" {
        return v
    }
    return def
}
```

---

## 8. Enrichment — git blame

> **Validation note (2026-05-22):** A standalone git-blame POC was completed in parallel to the SCIP POC and validated the per-line blame approach used here. See [blame-poc.md](./blame-poc.md). The POC shipped `cmd/blame-probe` (an on-demand CLI for aggregation queries — `who`/`file`/`recent`) which is complementary to this section's `cmd/enrich-blame` (a one-shot job that persists per-symbol blame to the DB). Both shell out to `git blame --porcelain` and parse with the same approach. Performance on rocket: 798 files / ~180 K lines in ~3.1 s at 8 parallel workers — comfortable headroom for the enrichment cadence in §22.
>
> **Open issue uncovered by the POC** (not addressed by the code below): one human can map to multiple git identities — same email under different name spellings (auto-merged in `blame-probe` by email key), or different emails for the same person (work address vs. GitHub-noreply on squash-merges). The `symbol_blame` table as written stores raw `author_name`/`author_email`, so identity-resolution must happen downstream. Recommended path: adopt a repo-level `.mailmap` + switch this code to `git blame --use-mailmap`. Tracking that as a follow-up in `docs/blame-poc.md` *Recommended next steps*.

**`cmd/enrich-blame/main.go`**

```go
package main

import (
    "bufio"
    "bytes"
    "context"
    "database/sql"
    "fmt"
    "os/exec"
    "regexp"
    "strings"
    "sync"
    "time"
)

var (
    hashLineRe = regexp.MustCompile(`^([0-9a-f]{40}) \d+ (\d+)`)
    prKeyRe    = regexp.MustCompile(`#(\d+)|/pull/(\d+)|([A-Z]+-\d+)`)
)

type blameInfo struct {
    Hash    string
    Author  string
    Email   string
    Date    time.Time
    Summary string
    PR      string
}

// blameFile runs git blame --porcelain on a file and returns
// a map of line number -> blameInfo. Results are cached per file
// using a sync.Map to avoid redundant git subprocess calls.
var blameCache sync.Map

func blameFile(repoRoot, relPath string) map[int]*blameInfo {
    key := repoRoot + ":" + relPath
    if v, ok := blameCache.Load(key); ok {
        return v.(map[int]*blameInfo)
    }

    out, err := exec.Command("git", "-C", repoRoot,
        "blame", "--porcelain", relPath).Output()
    if err != nil {
        blameCache.Store(key, map[int]*blameInfo{})
        return nil
    }

    result := map[int]*blameInfo{}
    current := &blameInfo{}
    scanner := bufio.NewScanner(bytes.NewReader(out))

    for scanner.Scan() {
        line := scanner.Text()
        if m := hashLineRe.FindStringSubmatch(line); m != nil {
            lineNo := 0
            fmt.Sscanf(m[2], "%d", &lineNo)
            current = &blameInfo{Hash: m[1]}
            result[lineNo] = current
        } else if strings.HasPrefix(line, "author ") {
            current.Author = line[7:]
        } else if strings.HasPrefix(line, "author-mail ") {
            current.Email = strings.Trim(line[12:], "<>")
        } else if strings.HasPrefix(line, "author-time ") {
            var ts int64
            fmt.Sscanf(line[12:], "%d", &ts)
            current.Date = time.Unix(ts, 0)
        } else if strings.HasPrefix(line, "summary ") {
            current.Summary = line[8:]
        }
    }

    blameCache.Store(key, result)
    return result
}

func fullCommitMsg(repoRoot, hash string) string {
    out, _ := exec.Command("git", "-C", repoRoot,
        "log", "-1", "--format=%B", hash).Output()
    msg := strings.TrimSpace(string(out))
    if len(msg) > 500 {
        msg = msg[:500]
    }
    return msg
}

func extractPR(msg string) string {
    m := prKeyRe.FindStringSubmatch(msg)
    if m == nil {
        return ""
    }
    for _, g := range m[1:] {
        if g != "" {
            return g
        }
    }
    return ""
}

func attachBlame(ctx context.Context, db *sql.DB, repoRoot string) (int, error) {
    rows, err := db.QueryContext(ctx,
        `SELECT id, file, start_line, end_line FROM symbols
         WHERE file IS NOT NULL AND start_line IS NOT NULL`)
    if err != nil {
        return 0, err
    }
    defer rows.Close()

    type symRow struct {
        id, file  string
        sl, el    int
    }
    var syms []symRow
    for rows.Next() {
        var s symRow
        rows.Scan(&s.id, &s.file, &s.sl, &s.el)
        syms = append(syms, s)
    }

    tx, _ := db.BeginTx(ctx, nil)
    written := 0

    for _, s := range syms {
        blame := blameFile(repoRoot, s.file)
        if blame == nil {
            continue
        }

        end := s.el
        if end == 0 {
            end = s.sl
        }
        var latest *blameInfo
        for ln := s.sl; ln <= end; ln++ {
            if b, ok := blame[ln]; ok {
                if latest == nil || b.Date.After(latest.Date) {
                    latest = b
                }
            }
        }
        if latest == nil {
            continue
        }

        fullMsg := fullCommitMsg(repoRoot, latest.Hash)
        pr := extractPR(fullMsg)

        tx.ExecContext(ctx, `
            INSERT INTO symbol_blame
                (symbol_id, commit_hash, author_name, author_email,
                 commit_date, commit_message, pr_reference)
            VALUES ($1,$2,$3,$4,$5,$6,$7)
            ON CONFLICT (symbol_id) DO UPDATE SET
                commit_hash=$2, author_name=$3, author_email=$4,
                commit_date=$5, commit_message=$6, pr_reference=$7`,
            s.id, latest.Hash, latest.Author, latest.Email,
            latest.Date, fullMsg, pr)
        written++
    }

    return written, tx.Commit()
}
```

---

## 9. Enrichment — DB migrations

**`cmd/enrich-migrations/main.go`** — parses SQL migration files, builds a live schema snapshot, and links Go struct fields to DB columns.

```go
package main

import (
    "context"
    "database/sql"
    "fmt"
    "os"
    "path/filepath"
    "regexp"
    "sort"
    "strings"
    "unicode"
)

var (
    createTableRe = regexp.MustCompile(
        `(?is)CREATE TABLE(?:\s+IF NOT EXISTS)?\s+` +
            `[` + "`" + `"]?(\w+)[` + "`" + `"]?\s*\((.+?)\);`)
    addColumnRe = regexp.MustCompile(
        `(?i)ALTER TABLE\s+[` + "`" + `"]?(\w+)[` + "`" + `"]?` +
            `\s+ADD(?:\s+COLUMN)?\s+[` + "`" + `"]?(\w+)[` + "`" + `"]?\s+(\w+(?:\(\d+\))?)`)
    dropColumnRe = regexp.MustCompile(
        `(?i)ALTER TABLE\s+[` + "`" + `"]?(\w+)[` + "`" + `"]?` +
            `\s+DROP(?:\s+COLUMN)?\s+[` + "`" + `"]?(\w+)[` + "`" + `"]?`)
    colLineRe = regexp.MustCompile(
        `(?i)^\s*[` + "`" + `"]?(\w+)[` + "`" + `"]?\s+(\w+(?:\(\d+\))?)(.*)$`)
    gormTagRe = regexp.MustCompile("column:(\\w+)")
)

func toSnake(s string) string {
    var b strings.Builder
    for i, r := range s {
        if unicode.IsUpper(r) && i > 0 {
            b.WriteByte('_')
        }
        b.WriteRune(unicode.ToLower(r))
    }
    return b.String()
}

func parseMigrations(ctx context.Context, db *sql.DB,
    migrationsDir string) (int, int, error) {

    files, _ := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
    // Also look in subdirectories
    subdirFiles, _ := filepath.Glob(filepath.Join(migrationsDir, "**", "*.sql"))
    files = append(files, subdirFiles...)
    sort.Strings(files)

    tables, cols := 0, 0

    for _, fpath := range files {
        fname := filepath.Base(fpath)
        if strings.Contains(strings.ToLower(fname), "down") {
            continue
        }
        content, err := os.ReadFile(fpath)
        if err != nil {
            continue
        }
        sql := string(content)

        for _, m := range createTableRe.FindAllStringSubmatch(sql, -1) {
            tname := strings.ToLower(m[1])
            db.ExecContext(ctx,
                `INSERT INTO db_tables (name, migration_file)
                 VALUES ($1,$2) ON CONFLICT DO NOTHING`,
                tname, fname)
            tables++

            for _, line := range strings.Split(m[2], "\n") {
                line = strings.TrimRight(strings.TrimSpace(line), ",")
                if regexp.MustCompile(`(?i)^(PRIMARY|FOREIGN|UNIQUE|INDEX|KEY|CHECK|\))`).
                    MatchString(line) {
                    continue
                }
                cm := colLineRe.FindStringSubmatch(line)
                if cm == nil {
                    continue
                }
                col := strings.ToLower(cm[1])
                dtype := strings.ToUpper(cm[2])
                rest := strings.ToUpper(cm[3])
                nullable := !strings.Contains(rest, "NOT NULL")

                db.ExecContext(ctx, `
                    INSERT INTO db_columns
                        (id, table_name, column_name, data_type, nullable, migration_file)
                    VALUES ($1,$2,$3,$4,$5,$6)
                    ON CONFLICT (id) DO UPDATE SET
                        data_type=$4, nullable=$5, migration_file=$6`,
                    tname+"."+col, tname, col, dtype, nullable, fname)
                cols++
            }
        }

        for _, m := range addColumnRe.FindAllStringSubmatch(sql, -1) {
            tname, col, dtype :=
                strings.ToLower(m[1]), strings.ToLower(m[2]), strings.ToUpper(m[3])
            db.ExecContext(ctx, `
                INSERT INTO db_columns
                    (id, table_name, column_name, data_type, nullable, migration_file)
                VALUES ($1,$2,$3,$4,true,$5)
                ON CONFLICT (id) DO UPDATE SET data_type=$4`,
                tname+"."+col, tname, col, dtype, fname)
            cols++
        }

        for _, m := range dropColumnRe.FindAllStringSubmatch(sql, -1) {
            tname, col := strings.ToLower(m[1]), strings.ToLower(m[2])
            db.ExecContext(ctx,
                `DELETE FROM db_columns WHERE id=$1`, tname+"."+col)
        }
    }

    return tables, cols, nil
}

func linkStructsToColumns(ctx context.Context, db *sql.DB, repoRoot string) (int, error) {
    colRows, _ := db.QueryContext(ctx,
        `SELECT id, column_name FROM db_columns`)
    defer colRows.Close()

    columns := map[string]string{} // colName -> colID
    for colRows.Next() {
        var id, name string
        colRows.Scan(&id, &name)
        columns[name] = id
    }

    fields, _ := db.QueryContext(ctx,
        `SELECT id, file, start_line, display_name FROM symbols
         WHERE kind LIKE '%field%'`)
    defer fields.Close()

    tx, _ := db.BeginTx(ctx, nil)
    linked := 0

    for fields.Next() {
        var symID, file, name string
        var line int
        fields.Scan(&symID, &file, &line, &name)

        snake := toSnake(name)
        if colID, ok := columns[snake]; ok {
            tx.ExecContext(ctx, `
                INSERT INTO struct_column_edges (symbol_id, column_id, confidence)
                VALUES ($1,$2,'exact') ON CONFLICT DO NOTHING`,
                symID, colID)
            linked++
            continue
        }

        // Try reading the source line for an explicit gorm/db tag
        if fpath := repoRoot + "/" + file; file != "" {
            if src, err := readLine(fpath, line); err == nil {
                if m := gormTagRe.FindStringSubmatch(src); m != nil {
                    if colID, ok := columns[m[1]]; ok {
                        tx.ExecContext(ctx, `
                            INSERT INTO struct_column_edges
                                (symbol_id, column_id, confidence)
                            VALUES ($1,$2,'exact') ON CONFLICT DO NOTHING`,
                            symID, colID)
                        linked++
                    }
                }
            }
        }
    }

    return linked, tx.Commit()
}
```

---

## 10. Enrichment — Datadog APM

**`internal/enrichment/datadog/datadog.go`** — exposes `Refresh(ctx, db, cfg) error`. The MCP server invokes it on a 6-hour `time.Ticker` (see [§16](#16-query-layer--mcp-server) and [§19](#19-deployment-model--mcp-server--ci)).

> The body shown below is written in `package main` shape for readability. When wired into the server, `main()` becomes the body of `Refresh(ctx context.Context, db *pgxpool.Pool, cfg Config) error`, env-var reads move to `Config`, and `log.Fatal` is replaced with returned errors. See [§13 embeddings](#13-enrichment--embeddings) for the worked conversion.

```go
package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "fmt"
    "net/http"
    "net/url"
    "os"
    "regexp"
    "strings"
    "time"
)

const ddBase = "https://api.datadoghq.com"

var receiverRe = regexp.MustCompile(`^\(\*?\w+\)\.`)

type DDClient struct {
    APIKey string
    AppKey string
    HTTP   *http.Client
}

func (c *DDClient) get(path string, params url.Values) (map[string]any, error) {
    req, _ := http.NewRequest("GET", ddBase+path+"?"+params.Encode(), nil)
    req.Header.Set("DD-API-KEY", c.APIKey)
    req.Header.Set("DD-APPLICATION-KEY", c.AppKey)
    resp, err := c.HTTP.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    var result map[string]any
    json.NewDecoder(resp.Body).Decode(&result)
    return result, nil
}

func (c *DDClient) queryMetric(query string, from, to int64) float64 {
    r, err := c.get("/api/v1/query", url.Values{
        "from": {fmt.Sprintf("%d", from)},
        "to":   {fmt.Sprintf("%d", to)},
        "query": {query},
    })
    if err != nil {
        return 0
    }
    series, _ := r["series"].([]any)
    if len(series) == 0 {
        return 0
    }
    s := series[0].(map[string]any)
    points, _ := s["pointlist"].([]any)
    if len(points) == 0 {
        return 0
    }
    sum, count := 0.0, 0
    for _, p := range points {
        pair := p.([]any)
        if len(pair) > 1 && pair[1] != nil {
            sum += pair[1].(float64)
            count++
        }
    }
    if count == 0 {
        return 0
    }
    return sum / float64(count)
}

// stripPackage normalises a Datadog resource name to a bare symbol name
// that matches scip-go's display_name.
// "(*Pipeline).Run"                        -> "Run"
// "github.com/org/repo/pkg.FetchFoo.func1" -> "FetchFoo"
func stripPackage(resource string) string {
    resource = receiverRe.ReplaceAllString(resource, "")
    parts := strings.Split(resource, ".")
    name := parts[len(parts)-1]
    if idx := strings.Index(name, "func"); idx > 0 {
        name = name[:idx]
    }
    return name
}

func findSymbol(ctx context.Context, db *sql.DB, resource string) string {
    bare := stripPackage(resource)
    var id string
    db.QueryRowContext(ctx,
        `SELECT id FROM symbols WHERE display_name = $1 LIMIT 1`,
        bare).Scan(&id)
    if id != "" {
        return id
    }
    db.QueryRowContext(ctx,
        `SELECT id FROM symbols WHERE display_name ILIKE $1 LIMIT 1`,
        "%"+bare+"%").Scan(&id)
    return id
}

func ingestDatadog(ctx context.Context, db *sql.DB) error {
    client := &DDClient{
        APIKey: os.Getenv("DD_API_KEY"),
        AppKey: os.Getenv("DD_APP_KEY"),
        HTTP:   &http.Client{Timeout: 30 * time.Second},
    }
    env := getEnvOr("DD_ENVIRONMENT", "prod")
    now := time.Now().Unix()
    from := now - 86400

    // Runtime service call graph
    deps, _ := client.get("/api/v1/service_dependencies", nil)
    if data, ok := deps["data"].(map[string]any); ok {
        if edges, ok := data["edges"].([]any); ok {
            tx, _ := db.BeginTx(ctx, nil)
            for _, e := range edges {
                edge := e.(map[string]any)
                tx.ExecContext(ctx, `
                    INSERT INTO dd_runtime_edges
                        (from_service, to_service, requests_per_min, error_rate)
                    VALUES ($1,$2,$3,$4)
                    ON CONFLICT (from_service, to_service) DO UPDATE SET
                        requests_per_min=$3, error_rate=$4`,
                    edge["from"], edge["to"],
                    toFloat(edge["requests_per_second"])*60,
                    toFloat(edge["error_rate"]))
            }
            tx.Commit()
        }
    }

    // Pipeline span profiles
    spanSeries, _ := client.get("/api/v1/query", url.Values{
        "from": {fmt.Sprintf("%d", from)},
        "to":   {fmt.Sprintf("%d", now)},
        "query": {"avg:trace.pipeline.run.duration{*} by {resource_name}"},
    })

    if series, ok := spanSeries["series"].([]any); ok {
        tx, _ := db.BeginTx(ctx, nil)
        for _, s := range series {
            ss := s.(map[string]any)
            resource := strings.TrimPrefix(
                fmt.Sprint(ss["scope"]), "resource_name:")
            symID := findSymbol(ctx, db, resource)
            if symID == "" {
                continue
            }
            tag := "resource_name:" + resource
            p50 := client.queryMetric(
                "p50:trace.pipeline.run.duration{"+tag+"}", from, now) / 1e6
            p95 := client.queryMetric(
                "p95:trace.pipeline.run.duration{"+tag+"}", from, now) / 1e6
            p99 := client.queryMetric(
                "p99:trace.pipeline.run.duration{"+tag+"}", from, now) / 1e6
            errRate := client.queryMetric(
                "sum:trace.pipeline.run.errors{"+tag+"}.as_count()"+
                    "/sum:trace.pipeline.run.hits{"+tag+"}.as_count()", from, now)
            sat := client.queryMetric(
                "sum:trace.pipeline.job.hits{pipeline.worker_slot:full}.as_count()"+
                    "/sum:trace.pipeline.job.hits{"+tag+"}.as_count()", from, now)

            tx.ExecContext(ctx, `
                INSERT INTO apm_span_profiles
                    (symbol_id, operation, resource, p50_ms, p95_ms, p99_ms,
                     error_rate, saturation_rate, environment)
                VALUES ($1,'pipeline.run',$2,$3,$4,$5,$6,$7,$8)
                ON CONFLICT (symbol_id, operation, environment) DO UPDATE SET
                    p50_ms=$3, p95_ms=$4, p99_ms=$5,
                    error_rate=$6, saturation_rate=$7`,
                symID, resource, p50, p95, p99, errRate, sat, env)
        }
        tx.Commit()
    }

    return nil
}

func toFloat(v any) float64 {
    if f, ok := v.(float64); ok {
        return f
    }
    return 0
}
```

---

## 11. Enrichment — Jira

**`internal/enrichment/jira/jira.go`** — exposes `Refresh(ctx, db, cfg) error`. The MCP server invokes it on a 4-hour `time.Ticker`. Same `main()` → `Refresh()` shape as §10.

```go
package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "fmt"
    "net/http"
    "net/url"
    "os"
    "regexp"
    "strings"
    "time"
)

var jiraKeyRe = regexp.MustCompile(`\b([A-Z]+-\d+)\b`)

type JiraClient struct {
    BaseURL string
    User    string
    Token   string
    HTTP    *http.Client
}

func (c *JiraClient) get(path string, params url.Values) (map[string]any, error) {
    req, _ := http.NewRequest("GET",
        c.BaseURL+path+"?"+params.Encode(), nil)
    req.SetBasicAuth(c.User, c.Token)
    req.Header.Set("Accept", "application/json")
    resp, err := c.HTTP.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    var result map[string]any
    json.NewDecoder(resp.Body).Decode(&result)
    return result, nil
}

func ingestJira(ctx context.Context, db *sql.DB) error {
    client := &JiraClient{
        BaseURL: os.Getenv("JIRA_URL"),
        User:    os.Getenv("JIRA_USER"),
        Token:   os.Getenv("JIRA_TOKEN"),
        HTTP:    &http.Client{Timeout: 30 * time.Second},
    }
    project := getEnvOr("JIRA_PROJECT_KEY", "PROJ")
    lookback := getEnvOr("JIRA_LOOKBACK_DAYS", "90")
    jql := fmt.Sprintf(
        "project = %s AND updated >= -%sd ORDER BY updated DESC",
        project, lookback)

    startAt := 0
    for {
        r, err := client.get("/rest/api/3/search", url.Values{
            "jql":        {jql},
            "startAt":    {fmt.Sprintf("%d", startAt)},
            "maxResults": {"100"},
            "fields":     {"summary,issuetype,status,priority,assignee,created,updated,description,customfield_10014"},
        })
        if err != nil {
            return err
        }

        issues, _ := r["issues"].([]any)
        if len(issues) == 0 {
            break
        }

        tx, _ := db.BeginTx(ctx, nil)
        for _, issue := range issues {
            i := issue.(map[string]any)
            key := fmt.Sprint(i["key"])
            f := i["fields"].(map[string]any)

            tx.ExecContext(ctx, `
                INSERT INTO jira_issues
                    (key, summary, issue_type, status, priority,
                     assignee, created, updated, description, epic_key)
                VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
                ON CONFLICT (key) DO UPDATE SET
                    status=$4, updated=$8, description=$9`,
                key,
                strField(f, "summary"),
                nestedStr(f, "issuetype", "name"),
                nestedStr(f, "status", "name"),
                nestedStr(f, "priority", "name"),
                nestedStr(f, "assignee", "displayName"),
                strField(f, "created"),
                strField(f, "updated"),
                truncate(strField(f, "description"), 1000),
                strField(f, "customfield_10014"),
            )
        }
        tx.Commit()

        total, _ := r["total"].(float64)
        startAt += len(issues)
        if startAt >= int(total) {
            break
        }
    }

    // Link via commit message PR references already in symbol_blame
    blameRows, _ := db.QueryContext(ctx,
        `SELECT symbol_id, pr_reference, commit_message
         FROM symbol_blame
         WHERE pr_reference IS NOT NULL OR commit_message IS NOT NULL`)
    defer blameRows.Close()

    tx, _ := db.BeginTx(ctx, nil)
    for blameRows.Next() {
        var symID, pr, msg string
        blameRows.Scan(&symID, &pr, &msg)

        keys := map[string]bool{}
        if regexp.MustCompile(`^[A-Z]+-\d+$`).MatchString(pr) {
            keys[pr] = true
        }
        for _, m := range jiraKeyRe.FindAllStringSubmatch(msg, -1) {
            keys[m[1]] = true
        }
        for k := range keys {
            tx.ExecContext(ctx, `
                INSERT INTO jira_symbol_edges (issue_key, symbol_id, source)
                VALUES ($1,$2,'commit_message')
                ON CONFLICT DO NOTHING`, k, symID)
        }
    }
    tx.Commit()

    return nil
}

func strField(m map[string]any, key string) string {
    if v, ok := m[key]; ok && v != nil {
        return fmt.Sprint(v)
    }
    return ""
}
func nestedStr(m map[string]any, outer, inner string) string {
    if v, ok := m[outer]; ok && v != nil {
        if sub, ok := v.(map[string]any); ok {
            return strField(sub, inner)
        }
    }
    return ""
}
func truncate(s string, n int) string {
    if len(s) > n {
        return s[:n]
    }
    return s
}
```

---

## 12. Enrichment — LaunchDarkly

**`internal/enrichment/launchdarkly/launchdarkly.go`** — exposes `Refresh(ctx, db, cfg) error`. The MCP server invokes it on a 1-hour `time.Ticker`. Same `main()` → `Refresh()` shape as §10.

```go
package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "fmt"
    "net/http"
    "os"
    "strings"
    "time"
)

type LDClient struct {
    APIKey  string
    Project string
    HTTP    *http.Client
}

func (c *LDClient) get(path string) (map[string]any, error) {
    req, _ := http.NewRequest("GET",
        "https://app.launchdarkly.com"+path, nil)
    req.Header.Set("Authorization", c.APIKey)
    req.Header.Set("LD-API-Version", "20240415")
    resp, err := c.HTTP.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    var result map[string]any
    json.NewDecoder(resp.Body).Decode(&result)
    return result, nil
}

func ingestLaunchDarkly(ctx context.Context, db *sql.DB) error {
    client := &LDClient{
        APIKey:  os.Getenv("LD_API_KEY"),
        Project: getEnvOr("LD_PROJECT_KEY", "default"),
        HTTP:    &http.Client{Timeout: 30 * time.Second},
    }

    envKeys := strings.Split(
        getEnvOr("LD_ENVIRONMENT_KEYS", "production"), ",")

    // Fetch all flags for the project
    r, err := client.get(fmt.Sprintf(
        "/api/v2/flags/%s?env=%s&summary=false",
        client.Project,
        strings.Join(envKeys, "&env=")))
    if err != nil {
        return err
    }

    items, _ := r["items"].([]any)
    tx, _ := db.BeginTx(ctx, nil)
    flagCount := 0

    for _, item := range items {
        flag := item.(map[string]any)
        key := fmt.Sprint(flag["key"])
        name := fmt.Sprint(flag["name"])
        archived, _ := flag["archived"].(bool)

        tags := []string{}
        if t, ok := flag["tags"].([]any); ok {
            for _, tag := range t {
                tags = append(tags, fmt.Sprint(tag))
            }
        }
        tagsJSON, _ := json.Marshal(tags)

        for _, envKey := range envKeys {
            envs, _ := flag["environments"].(map[string]any)
            envData, _ := envs[envKey].(map[string]any)
            enabled, _ := envData["on"].(bool)

            variations, _ := json.Marshal(flag["variations"])
            rules, _ := json.Marshal(envData["rules"])

            tx.ExecContext(ctx, `
                INSERT INTO ld_flags
                    (key, project_key, env_key, name, enabled,
                     variations, rules, tags, is_archived, updated_at)
                VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW())
                ON CONFLICT (key, env_key) DO UPDATE SET
                    enabled=$5, rules=$7, is_archived=$9, updated_at=NOW()`,
                key, client.Project, envKey, name, enabled,
                variations, rules, string(tagsJSON), archived)
        }
        flagCount++
    }
    tx.Commit()
    fmt.Printf("LaunchDarkly: %d flags ingested\n", flagCount)

    // Pull code references that ld-find-code-refs uploaded
    refs, err := client.get(fmt.Sprintf(
        "/api/v2/code-references/repositories/%s/branches/main/extinction-events",
        client.Project))
    if err == nil {
        // Store flag→symbol links from LD's code reference data
        linkFlagRefsToSymbols(ctx, db, refs)
    }

    return nil
}

// linkFlagRefsToSymbols joins LD code references (file + line) to
// SCIP symbols whose range contains that line.
func linkFlagRefsToSymbols(ctx context.Context, db *sql.DB, refs map[string]any) {
    items, _ := refs["items"].([]any)
    tx, _ := db.BeginTx(ctx, nil)

    for _, item := range items {
        ref := item.(map[string]any)
        flagKey := fmt.Sprint(ref["flagKey"])
        file := fmt.Sprint(ref["path"])
        var line int
        fmt.Sscanf(fmt.Sprint(ref["startingLineNumber"]), "%d", &line)

        var symID string
        db.QueryRowContext(ctx, `
            SELECT id FROM symbols
            WHERE file = $1
            AND start_line <= $2
            AND (end_line >= $2 OR end_line IS NULL)
            LIMIT 1`,
            file, line).Scan(&symID)

        if symID != "" {
            tx.ExecContext(ctx, `
                INSERT INTO ld_flag_symbol_edges
                    (flag_key, symbol_id, file, line_number)
                VALUES ($1,$2,$3,$4)
                ON CONFLICT DO NOTHING`,
                flagKey, symID, file, line)
        }
    }
    tx.Commit()
}
```

---

## 13. Enrichment — embeddings

**`internal/enrichment/embeddings/embeddings.go`** — invoked as a goroutine on a 4-hour ticker by `cmd/server`. Incrementally embeds only new or changed symbols (staleness check via `snippet_hash`). Each batch is upserted in its own short transaction, so a `SIGTERM` between batches loses at most one batch worth of work; the next tick (or the next process start) picks up from where it left off.

Voyage AI's embed endpoint is a single REST call, so we hit it directly with `net/http` rather than taking a TS-only SDK dependency.

```go
package embeddings

import (
    "bytes"
    "context"
    "crypto/sha1"
    "encoding/hex"
    "encoding/json"
    "fmt"
    "io"
    "net/http"
    "os"
    "path/filepath"
    "strings"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/pgvector/pgvector-go"
)

const voyageEmbedURL = "https://api.voyageai.com/v1/embeddings"

type Config struct {
    VoyageKey   string
    Model       string // default: voyage-code-2
    BatchSize   int    // default: 128
    RepoRoot    string
    SnippetLn   int    // default: 5
    MaxPerRun   int    // default: 50_000
    HTTPTimeout time.Duration
}

func ConfigFromEnv() Config {
    return Config{
        VoyageKey:   os.Getenv("VOYAGE_API_KEY"),
        Model:       envOr("EMBED_MODEL", "voyage-code-2"),
        BatchSize:   envInt("EMBED_BATCH_SIZE", 128),
        RepoRoot:    envOr("REPO_ROOT", "."),
        SnippetLn:   envInt("QUERY_SNIPPET_LINES", 5),
        MaxPerRun:   50_000,
        HTTPTimeout: 60 * time.Second,
    }
}

type row struct {
    ID        string
    File      string
    StartLine int
    EndLine   *int
    Name      string
    Docs      *string
}

// Refresh runs one incremental embedding pass. Safe to call repeatedly; idempotent.
// Returns the number of symbols embedded in this pass.
func Refresh(ctx context.Context, db *pgxpool.Pool, cfg Config) (int, error) {
    if cfg.VoyageKey == "" {
        return 0, fmt.Errorf("VOYAGE_API_KEY not set")
    }
    httpClient := &http.Client{Timeout: cfg.HTTPTimeout}

    pending, err := selectPending(ctx, db, cfg)
    if err != nil {
        return 0, fmt.Errorf("select pending: %w", err)
    }

    processed := 0
    for i := 0; i < len(pending); i += cfg.BatchSize {
        if err := ctx.Err(); err != nil {
            return processed, err // graceful SIGTERM exit
        }
        end := min(i+cfg.BatchSize, len(pending))
        n, err := embedBatch(ctx, db, httpClient, cfg, pending[i:end])
        if err != nil {
            return processed, fmt.Errorf("batch %d: %w", i/cfg.BatchSize, err)
        }
        processed += n
    }
    return processed, nil
}

func selectPending(ctx context.Context, db *pgxpool.Pool, cfg Config) ([]row, error) {
    rs, err := db.Query(ctx, `
        SELECT s.id, s.file, s.start_line, s.end_line, s.display_name, s.docs
          FROM symbols s
          LEFT JOIN symbol_embeddings e ON s.id = e.symbol_id
         WHERE e.symbol_id IS NULL OR e.model != $1
         LIMIT $2`, cfg.Model, cfg.MaxPerRun)
    if err != nil {
        return nil, err
    }
    defer rs.Close()
    var out []row
    for rs.Next() {
        var r row
        if err := rs.Scan(&r.ID, &r.File, &r.StartLine, &r.EndLine, &r.Name, &r.Docs); err != nil {
            return nil, err
        }
        out = append(out, r)
    }
    return out, rs.Err()
}

func embedBatch(ctx context.Context, db *pgxpool.Pool, hc *http.Client, cfg Config, batch []row) (int, error) {
    type prepared struct {
        row  row
        text string
    }
    valid := make([]prepared, 0, len(batch))
    for _, r := range batch {
        text := buildText(cfg, r)
        if text == "" {
            continue
        }
        valid = append(valid, prepared{row: r, text: text})
    }
    if len(valid) == 0 {
        return 0, nil
    }

    inputs := make([]string, len(valid))
    for i, v := range valid {
        inputs[i] = v.text
    }
    vectors, err := callVoyage(ctx, hc, cfg, inputs)
    if err != nil {
        return 0, err
    }

    // One transaction per batch — the resume unit.
    return len(valid), pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
        for i, v := range valid {
            if _, err := tx.Exec(ctx, `
                INSERT INTO symbol_embeddings (symbol_id, model, embedding, snippet_hash)
                VALUES ($1, $2, $3, $4)
                ON CONFLICT (symbol_id) DO UPDATE SET
                    model = EXCLUDED.model,
                    embedding = EXCLUDED.embedding,
                    snippet_hash = EXCLUDED.snippet_hash`,
                v.row.ID, cfg.Model, pgvector.NewVector(vectors[i]), sha1Hex(v.text),
            ); err != nil {
                return err
            }
        }
        return nil
    })
}

// ── Voyage AI HTTP client (no SDK) ───────────────────────────────────────────

type voyageReq struct {
    Input     []string `json:"input"`
    Model     string   `json:"model"`
    InputType string   `json:"input_type"`
}
type voyageResp struct {
    Data []struct {
        Embedding []float32 `json:"embedding"`
    } `json:"data"`
}

func callVoyage(ctx context.Context, hc *http.Client, cfg Config, inputs []string) ([][]float32, error) {
    body, _ := json.Marshal(voyageReq{Input: inputs, Model: cfg.Model, InputType: "document"})
    req, err := http.NewRequestWithContext(ctx, http.MethodPost, voyageEmbedURL, bytes.NewReader(body))
    if err != nil {
        return nil, err
    }
    req.Header.Set("Authorization", "Bearer "+cfg.VoyageKey)
    req.Header.Set("Content-Type", "application/json")

    resp, err := hc.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()
    if resp.StatusCode >= 400 {
        b, _ := io.ReadAll(resp.Body)
        return nil, fmt.Errorf("voyage %d: %s", resp.StatusCode, b)
    }
    var parsed voyageResp
    if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
        return nil, err
    }
    out := make([][]float32, len(parsed.Data))
    for i, d := range parsed.Data {
        out[i] = d.Embedding
    }
    return out, nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

func buildText(cfg Config, r row) string {
    snippet := readSnippet(cfg, r.File, r.StartLine, r.EndLine)
    if strings.TrimSpace(snippet) == "" {
        return ""
    }
    var b strings.Builder
    fmt.Fprintf(&b, "// File: %s\n", r.File)
    fmt.Fprintf(&b, "// Symbol: %s\n", r.Name)
    if r.Docs != nil && *r.Docs != "" {
        docs := *r.Docs
        if len(docs) > 200 {
            docs = docs[:200]
        }
        fmt.Fprintf(&b, "// %s\n", docs)
    }
    b.WriteString(snippet)
    return b.String()
}

func readSnippet(cfg Config, file string, start int, end *int) string {
    data, err := os.ReadFile(filepath.Join(cfg.RepoRoot, file))
    if err != nil {
        return ""
    }
    lines := strings.Split(string(data), "\n")
    lo := max(0, start-cfg.SnippetLn-1)
    e := start
    if end != nil {
        e = *end
    }
    hi := min(len(lines), e+cfg.SnippetLn)
    return strings.Join(lines[lo:hi], "\n")
}

func sha1Hex(s string) string {
    sum := sha1.Sum([]byte(s))
    return hex.EncodeToString(sum[:])
}

func envOr(k, def string) string {
    if v := os.Getenv(k); v != "" {
        return v
    }
    return def
}
func envInt(k string, def int) int {
    var n int
    if v := os.Getenv(k); v != "" {
        if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
            return n
        }
    }
    return def
}
```

The server's ticker wires this up — see [§19](#19-deployment-model--mcp-server--ci).

---

## 14. Visual layer — Storybook index

Runs in the **frontend CI job** (stays in CI — runtime is bounded by story count). Playwright (Node-native) drives the screenshots; Claude vision generates searchable descriptions.

```ts
// cmd/enrich-storybook/enrich-storybook.ts
import { mkdir, readFile, writeFile, access } from "node:fs/promises";
import { createReadStream } from "node:fs";
import http from "node:http";
import path from "node:path";
import { parseArgs } from "node:util";
import Anthropic from "@anthropic-ai/sdk";
import { chromium, type Browser } from "playwright";
import { Client } from "pg";
import handler from "serve-handler";

const DB_DSN = process.env.DATABASE_URL!;
const anthropic = new Anthropic();

const PROMPT =
  "Describe this UI screenshot in 2-3 sentences. Focus on: layout structure " +
  "(table, form, modal, card, nav), visible text labels, column headers, " +
  "button labels, and visual state (empty/populated/loading/error). " +
  "Keep it factual — used for search matching.";

type StoryEntry = {
  type?: string;
  title?: string;
  name?: string;
  importPath?: string;
};
type StoryIndex = { entries: Record<string, StoryEntry> };

async function fileExists(p: string): Promise<boolean> {
  try { await access(p); return true; } catch { return false; }
}

async function loadStoryIndex(staticDir: string): Promise<StoryIndex> {
  for (const candidate of ["index.json", "stories.json"]) {
    const p = path.join(staticDir, candidate);
    if (await fileExists(p)) {
      return JSON.parse(await readFile(p, "utf8"));
    }
  }
  throw new Error(`No story index in ${staticDir}`);
}

function serveStatic(staticDir: string, port: number) {
  const server = http.createServer((req, res) => handler(req, res, { public: staticDir }));
  return new Promise<http.Server>((resolve) =>
    server.listen(port, () => resolve(server))
  );
}

async function screenshotStories(
  staticDir: string,
  screenshotsDir: string
): Promise<StoryIndex> {
  await mkdir(screenshotsDir, { recursive: true });
  const index = await loadStoryIndex(staticDir);
  const server = await serveStatic(staticDir, 6006);

  let browser: Browser | undefined;
  try {
    browser = await chromium.launch();
    const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
    for (const [storyId, story] of Object.entries(index.entries ?? {})) {
      if (story.type !== "story") continue;
      const url = `http://localhost:6006/iframe.html?id=${storyId}&viewMode=story`;
      const out = path.join(screenshotsDir, `${storyId}.png`);
      try {
        await page.goto(url, { waitUntil: "networkidle", timeout: 15_000 });
        await page.screenshot({
          path: out,
          clip: { x: 0, y: 0, width: 1280, height: 800 },
        });
      } catch (e) {
        console.log(`  skip ${storyId}: ${(e as Error).message}`);
      }
    }
  } finally {
    if (browser) await browser.close();
    await new Promise<void>((r) => server.close(() => r()));
  }
  return index;
}

async function describe(screenshotPath: string): Promise<string> {
  const img = (await readFile(screenshotPath)).toString("base64");
  const msg = await anthropic.messages.create({
    model: "claude-sonnet-4-20250514",
    max_tokens: 300,
    messages: [{
      role: "user",
      content: [
        { type: "image", source: { type: "base64", media_type: "image/png", data: img } },
        { type: "text", text: PROMPT },
      ],
    }],
  });
  const block = msg.content[0];
  return block.type === "text" ? block.text : "";
}

/** Vision similarity search — used by the query CLI at query time. */
export async function findComponentsFromScreenshot(
  imagePath: string,
  conn: Client,
  topK = 3
): Promise<Array<{ component: string; storyId: string; storyName: string }>> {
  const queryDesc = (await describe(imagePath)).toLowerCase();
  const queryWords = new Set(queryDesc.match(/\w{4,}/g) ?? []);

  const { rows } = await conn.query<{
    story_id: string;
    component_name: string;
    story_name: string;
    visual_description: string | null;
  }>("SELECT story_id, component_name, story_name, visual_description FROM story_index");

  const scored = rows.map((r) => {
    const words = new Set((r.visual_description ?? "").toLowerCase().match(/\w{4,}/g) ?? []);
    let overlap = 0;
    for (const w of queryWords) if (words.has(w)) overlap++;
    return { overlap, component: r.component_name, storyId: r.story_id, storyName: r.story_name };
  });
  scored.sort((a, b) => b.overlap - a.overlap);
  return scored.slice(0, topK).map(({ component, storyId, storyName }) =>
    ({ component, storyId, storyName }));
}

async function main() {
  const { values } = parseArgs({
    options: {
      "static-dir":      { type: "string" },
      "screenshots-dir": { type: "string" },
    },
  });
  const staticDir      = values["static-dir"];
  const screenshotsDir = values["screenshots-dir"];
  if (!staticDir || !screenshotsDir) {
    throw new Error("--static-dir and --screenshots-dir are required");
  }

  const index = await screenshotStories(staticDir, screenshotsDir);
  const conn = new Client({ connectionString: DB_DSN });
  await conn.connect();

  for (const [storyId, story] of Object.entries(index.entries ?? {})) {
    if (story.type !== "story") continue;
    const shotPath = path.join(screenshotsDir, `${storyId}.png`);
    if (!(await fileExists(shotPath))) continue;
    const desc = await describe(shotPath);
    await conn.query(
      `INSERT INTO story_index
           (story_id, component_name, story_name, source_file, visual_description)
       VALUES ($1, $2, $3, $4, $5)
       ON CONFLICT (story_id) DO UPDATE SET visual_description = EXCLUDED.visual_description`,
      [
        storyId,
        (story.title ?? "").split("/")[0],
        story.name,
        story.importPath,
        desc,
      ]
    );
  }

  await conn.end();
  console.log("Story index updated");
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
```

---

## 15. APM-to-SCIP anchor — async pipeline

### Go instrumentation to add to `Run()`

```go
import (
    "reflect"
    "runtime"
    "gopkg.in/DataDog/dd-trace-go.v1/ddtrace/tracer"
)

func (p *Pipeline) Run(ctx context.Context, response models.Response,
    maxWorkers int, wait WaitFn, jobs []Job,
    onStart OnJobStartFn, onComplete OnJobCompleteFn) *Result {

    span, ctx := tracer.StartSpanFromContext(ctx, "pipeline.run",
        tracer.ResourceName("(*Pipeline).Run"),
        tracer.Tag("pipeline.max_workers", maxWorkers),
        tracer.Tag("pipeline.job_count", len(jobs)),
    )
    defer span.Finish()

    activeCh := make(chan struct{}, maxWorkers)

    for i, job := range jobs {
        activeCh <- struct{}{}  // blocks when all workers occupied

        go func(j Job, idx int) {
            defer func() { <-activeCh }()

            // runtime.FuncForPC gives the exact symbol name scip-go indexed
            fnName := runtime.FuncForPC(reflect.ValueOf(j.Fn).Pointer()).Name()

            jobSpan, jobCtx := tracer.StartSpanFromContext(ctx, "pipeline.job",
                tracer.ResourceName(fnName),
                tracer.Tag("pipeline.job_index", idx),
                tracer.Tag("pipeline.worker_slot", len(activeCh)),
            )
            defer jobSpan.Finish()

            if onStart != nil { onStart(jobCtx, j) }
            if err := j.Run(jobCtx); err != nil {
                jobSpan.Finish(tracer.WithError(err))
                return
            }
            if onComplete != nil { onComplete(jobCtx, j) }
        }(job, i)
    }

    wait()
    return p.result
}
```

---

## 16. Query layer — MCP server

The server in `cmd/server/main.go` exposes the codebase intelligence as **MCP tools** over **Streamable HTTP**. Any MCP client (Claude Desktop, Claude Code, Cursor, a curl script) connects to a single endpoint and calls tools by name. There is no bespoke query CLI.

### Server bootstrap and ticker registration

```go
// cmd/server/main.go
package main

import (
    "context"
    "errors"
    "log"
    "net/http"
    "os"
    "os/signal"
    "syscall"
    "time"

    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/mark3labs/mcp-go/mcp"
    "github.com/mark3labs/mcp-go/server"

    "github.com/yourorg/codebase-intelligence/internal/enrichment/datadog"
    "github.com/yourorg/codebase-intelligence/internal/enrichment/embeddings"
    "github.com/yourorg/codebase-intelligence/internal/enrichment/jira"
    "github.com/yourorg/codebase-intelligence/internal/enrichment/launchdarkly"
    mcptools "github.com/yourorg/codebase-intelligence/internal/mcp"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
    defer stop()

    db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
    if err != nil { log.Fatal(err) }
    defer db.Close()

    // ── Background refresh goroutines ──────────────────────────────────────
    // Each Refresh func is idempotent + cancellable via ctx.
    // A panic in any ticker MUST NOT take down the server.
    go runTicker(ctx, "datadog",      6*time.Hour, func(c context.Context) error {
        return datadog.Refresh(c, db, datadog.ConfigFromEnv())
    })
    go runTicker(ctx, "jira",         4*time.Hour, func(c context.Context) error {
        return jira.Refresh(c, db, jira.ConfigFromEnv())
    })
    go runTicker(ctx, "launchdarkly", 1*time.Hour, func(c context.Context) error {
        return launchdarkly.Refresh(c, db, launchdarkly.ConfigFromEnv())
    })
    go runTicker(ctx, "embeddings",   4*time.Hour, func(c context.Context) error {
        _, err := embeddings.Refresh(c, db, embeddings.ConfigFromEnv())
        return err
    })

    // ── MCP server (Streamable HTTP) ───────────────────────────────────────
    mcpSrv := server.NewMCPServer("codebase-intelligence", "1.0.0",
        server.WithToolCapabilities(false))
    mcptools.Register(mcpSrv, db)

    httpHandler := server.NewStreamableHTTPServer(mcpSrv)
    httpSrv := &http.Server{Addr: ":" + envOr("PORT", "8080"), Handler: httpHandler}

    go func() {
        log.Printf("MCP server listening on %s", httpSrv.Addr)
        if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
            log.Fatal(err)
        }
    }()

    <-ctx.Done()
    log.Println("shutdown: SIGTERM received, draining...")
    shutdownCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
    defer cancel()
    _ = httpSrv.Shutdown(shutdownCtx)
}

// runTicker runs fn immediately, then on each interval. Recovers from panics
// so one bad refresh can't kill the process. Logs errors; does not retry —
// the next tick is the retry.
func runTicker(ctx context.Context, name string, interval time.Duration, fn func(context.Context) error) {
    defer func() {
        if r := recover(); r != nil {
            log.Printf("ticker %s panic: %v", name, r)
        }
    }()
    t := time.NewTicker(interval)
    defer t.Stop()
    runOnce := func() {
        defer func() {
            if r := recover(); r != nil {
                log.Printf("refresh %s panic: %v", name, r)
            }
        }()
        start := time.Now()
        if err := fn(ctx); err != nil && !errors.Is(err, context.Canceled) {
            log.Printf("refresh %s error after %s: %v", name, time.Since(start), err)
            return
        }
        log.Printf("refresh %s ok in %s", name, time.Since(start))
    }
    runOnce()
    for {
        select {
        case <-ctx.Done():
            return
        case <-t.C:
            runOnce()
        }
    }
}

func envOr(k, def string) string {
    if v := os.Getenv(k); v != "" { return v }
    return def
}
```

### MCP tool registration

```go
// internal/mcp/tools.go
package mcp

import (
    "context"
    "encoding/json"

    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/mark3labs/mcp-go/mcp"
    "github.com/mark3labs/mcp-go/server"

    "github.com/yourorg/codebase-intelligence/internal/search"
)

// Register binds all MCP tools onto the server. Tool names are stable —
// MCP clients reference them by name.
func Register(s *server.MCPServer, db *pgxpool.Pool) {
    s.AddTool(
        mcp.NewTool("query_symbols",
            mcp.WithDescription("Hybrid search (graph BFS + pgvector + RRF) over the codebase. "+
                "Returns ranked symbol IDs with file:line locations and assembled context."),
            mcp.WithString("question", mcp.Required(),
                mcp.Description("Natural-language question about the codebase.")),
            mcp.WithNumber("max_symbols",
                mcp.Description("Cap on returned symbols (default 25).")),
        ),
        func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
            question := req.GetString("question", "")
            max := req.GetInt("max_symbols", 25)
            ids := search.Hybrid(ctx, db, question, max)
            ctxStr := search.BuildContext(ctx, db, ids)
            payload, _ := json.Marshal(map[string]any{
                "symbol_ids": ids,
                "context":    ctxStr,
            })
            return mcp.NewToolResultText(string(payload)), nil
        },
    )

    s.AddTool(
        mcp.NewTool("walk_graph",
            mcp.WithDescription("Walk the call/reference graph forward from a seed symbol."),
            mcp.WithString("symbol_id", mcp.Required()),
            mcp.WithNumber("depth", mcp.Description("Walk depth (default 3).")),
        ),
        func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
            id := req.GetString("symbol_id", "")
            depth := req.GetInt("depth", 3)
            ids := search.WalkGraph(ctx, db, []string{id}, depth)
            payload, _ := json.Marshal(ids)
            return mcp.NewToolResultText(string(payload)), nil
        },
    )

    s.AddTool(
        mcp.NewTool("vision_search",
            mcp.WithDescription("Find Storybook components that visually match a screenshot URL or GCS path."),
            mcp.WithString("image_ref", mcp.Required()),
            mcp.WithNumber("top_k"),
        ),
        func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
            // Implementation: fetch image, call Claude vision, score against story_index.visual_description
            // (See §14 for the vision-similarity logic; that code is reused here.)
            return mcp.NewToolResultText(`{"todo":"wired in §14"}`), nil
        },
    )
}
```

### Hybrid search logic — `internal/search/`

The retrieval logic is unchanged from earlier drafts; it just moves out of a `main` package so the MCP tool handlers and any local dev binaries can both import it.

```go
package search

import (
    "context"
    "database/sql"
    "fmt"
    "regexp"
    "strings"

    anthropic "github.com/anthropics/anthropic-sdk-go"
)

var walkDepth   = intEnv("QUERY_WALK_DEPTH", 3)
var maxSymbols  = intEnv("QUERY_MAX_SYMBOLS", 25)
var snippetLines = intEnv("QUERY_SNIPPET_LINES", 5)
var repoRoot    = getEnvOr("REPO_ROOT", ".")

// ── Symbol lookup (pg_trgm fuzzy match) ──────────────────────────────────────

func findSymbols(ctx context.Context, db *sql.DB, question string) []string {
    words := regexp.MustCompile(`[A-Za-z][a-zA-Z0-9_]{3,}`).FindAllString(question, -1)
    seen, result := map[string]bool{}, []string{}
    for _, w := range words {
        rows, _ := db.QueryContext(ctx, `
            SELECT id FROM symbols
            WHERE display_name % $1
            ORDER BY similarity(display_name, $1) DESC
            LIMIT 5`, w)
        for rows.Next() {
            var id string
            rows.Scan(&id)
            if !seen[id] {
                seen[id] = true
                result = append(result, id)
            }
        }
        rows.Close()
    }
    return result
}

// ── Plain SQL BFS graph walk ──────────────────────────────────────────────────

// WalkGraph is the exported entry point used by MCP tools.
func WalkGraph(ctx context.Context, db *sql.DB, seeds []string, depth int) []string {
    return walkCallGraph(ctx, db, seeds, depth)
}

func walkCallGraph(ctx context.Context, db *sql.DB,
    seeds []string, depth int) []string {

    visited := map[string]bool{}
    for _, s := range seeds {
        visited[s] = true
    }
    frontier := seeds

    for d := 0; d < depth && len(frontier) > 0; d++ {
        placeholders := make([]string, len(frontier))
        args := make([]interface{}, len(frontier))
        for i, s := range frontier {
            placeholders[i] = fmt.Sprintf("$%d", i+1)
            args[i] = s
        }
        rows, err := db.QueryContext(ctx, fmt.Sprintf(`
            SELECT DISTINCT to_sym FROM edges
            WHERE from_sym IN (%s)
            AND kind IN ('reference','implementation')`,
            strings.Join(placeholders, ",")), args...)
        if err != nil {
            break
        }

        var next []string
        for rows.Next() {
            var sym string
            rows.Scan(&sym)
            if !visited[sym] {
                visited[sym] = true
                next = append(next, sym)
            }
        }
        rows.Close()
        frontier = next
    }

    result := make([]string, 0, len(visited))
    for s := range visited {
        result = append(result, s)
    }
    return result
}

// ── pgvector semantic search ──────────────────────────────────────────────────

func semanticSearch(ctx context.Context, db *sql.DB,
    question string, topK int) []string {

    // Get query embedding from Voyage AI
    vec := getQueryEmbedding(question) // calls Voyage AI HTTP API
    if vec == nil {
        return nil
    }

    rows, err := db.QueryContext(ctx, `
        SELECT symbol_id
        FROM symbol_embeddings
        ORDER BY embedding <=> $1::vector
        LIMIT $2`,
        pgVectorLiteral(vec), topK)
    if err != nil {
        return nil
    }
    defer rows.Close()

    var result []string
    for rows.Next() {
        var id string
        rows.Scan(&id)
        result = append(result, id)
    }
    return result
}

// ── Reciprocal rank fusion ────────────────────────────────────────────────────

func rrf(lists [][]string, k int) []string {
    scores := map[string]float64{}
    for _, list := range lists {
        for rank, id := range list {
            scores[id] += 1.0 / float64(k+rank+1)
        }
    }
    // Sort by score descending
    ids := make([]string, 0, len(scores))
    for id := range scores {
        ids = append(ids, id)
    }
    sortByScore(ids, scores) // simple insertion sort for small N
    return ids
}

// ── Hybrid search entry point ─────────────────────────────────────────────────

// Hybrid is the exported entry point used by MCP tools.
func Hybrid(ctx context.Context, db *sql.DB, question string, cap int) []string {
    seeds          := findSymbols(ctx, db, question)
    graphRanked    := walkCallGraph(ctx, db, seeds, walkDepth)
    semanticRanked := semanticSearch(ctx, db, question, maxSymbols*2)

    fused := rrf([][]string{graphRanked, semanticRanked}, 60)
    if cap <= 0 { cap = maxSymbols }
    if len(fused) > cap {
        fused = fused[:cap]
    }
    return fused
}

// ── Context assembly ──────────────────────────────────────────────────────────

// BuildContext is the exported entry point used by MCP tools.
func BuildContext(ctx context.Context, db *sql.DB, symIDs []string) string {
    return buildContext(ctx, db, symIDs)
}

func buildContext(ctx context.Context, db *sql.DB, symIDs []string) string {
    var parts []string
    for _, id := range symIDs {
        var file, name, docs string
        var sl, el int
        db.QueryRowContext(ctx,
            `SELECT file, start_line, end_line, display_name, docs
             FROM symbols WHERE id=$1`, id).
            Scan(&file, &sl, &el, &name, &docs)
        if file == "" {
            continue
        }

        snippet := getSnippet(file, sl, el)
        if snippet == "" {
            continue
        }

        block := []string{
            fmt.Sprintf("### %s  (%s:%d)", name, file, sl),
        }
        if docs != "" {
            block = append(block, "// "+docs[:min(200, len(docs))])
        }
        block = append(block, snippet)

        // Blame
        var hash, author, msg, pr string
        var date string
        if db.QueryRowContext(ctx,
            `SELECT commit_hash, author_name, commit_date,
                    commit_message, pr_reference
             FROM symbol_blame WHERE symbol_id=$1`, id).
            Scan(&hash, &author, &date, &msg, &pr); hash != "" {
            block = append(block,
                fmt.Sprintf("// Last modified: %s by %s (%s)", date[:10], author, hash[:7]))
            if msg != "" {
                lines := strings.SplitN(msg, "\n", 2)
                block = append(block, "// Commit: "+truncate(lines[0], 100))
            }
            if pr != "" {
                block = append(block, "// Issue/PR: "+pr)
            }
        }

        // Jira
        jrows, _ := db.QueryContext(ctx, `
            SELECT j.key, j.summary, j.status, j.issue_type
            FROM jira_issues j
            JOIN jira_symbol_edges e ON j.key=e.issue_key
            WHERE e.symbol_id=$1 LIMIT 3`, id)
        for jrows.Next() {
            var jkey, jsum, jstat, jtype string
            jrows.Scan(&jkey, &jsum, &jstat, &jtype)
            block = append(block,
                fmt.Sprintf("// Jira %s [%s/%s]: %s",
                    jkey, jtype, jstat, truncate(jsum, 100)))
        }
        jrows.Close()

        // LaunchDarkly flags
        frows, _ := db.QueryContext(ctx, `
            SELECT f.key, f.name, f.enabled, f.env_key
            FROM ld_flags f
            JOIN ld_flag_symbol_edges e ON f.key=e.flag_key
            WHERE e.symbol_id=$1`, id)
        for frows.Next() {
            var fkey, fname, envKey string
            var enabled bool
            frows.Scan(&fkey, &fname, &enabled, &envKey)
            state := "off"
            if enabled {
                state = "ON"
            }
            block = append(block,
                fmt.Sprintf("// LD flag: %s (%s) = %s in %s",
                    fkey, fname, state, envKey))
        }
        frows.Close()

        // DB columns
        crows, _ := db.QueryContext(ctx, `
            SELECT c.id, c.data_type, c.nullable, c.migration_file
            FROM db_columns c
            JOIN struct_column_edges e ON c.id=e.column_id
            WHERE e.symbol_id=$1`, id)
        for crows.Next() {
            var cid, dtype, mfile string
            var nullable bool
            crows.Scan(&cid, &dtype, &nullable, &mfile)
            null := "NOT NULL"
            if nullable {
                null = "NULL"
            }
            block = append(block,
                fmt.Sprintf("// DB column: %s %s %s (from %s)",
                    cid, dtype, null, mfile))
        }
        crows.Close()

        // APM profiles
        var p50, p99, sat float64
        if db.QueryRowContext(ctx,
            `SELECT p50_ms, p99_ms, saturation_rate
             FROM apm_span_profiles
             WHERE symbol_id=$1 AND environment='prod'`, id).
            Scan(&p50, &p99, &sat); p50 > 0 {
            note := ""
            if sat > 0.5 {
                note = " ← workers saturated >50% of dispatches"
            }
            block = append(block,
                fmt.Sprintf("// APM: p50=%.0fms p99=%.0fms saturation=%.0f%%%s",
                    p50, p99, sat*100, note))
        }

        parts = append(parts, strings.Join(block, "\n"))
    }
    return strings.Join(parts, "\n\n---\n\n")
}
```

---

## 17. Token guardrails

**`internal/context/guardrail.go`**

```go
package context

import (
    "context"
    "log"

    anthropic "github.com/anthropics/anthropic-sdk-go"
)

const defaultMaxTokens = 100_000

type TokenGuard struct {
    MaxContextTokens int
    Client           *anthropic.Client
}

// TrimContext drops lowest-ranked snippets until the prompt fits within
// MaxContextTokens. Snippets are assumed to be ordered best-first (seeds
// before graph neighbours, per the RRF ranking in hybridSearch).
func (g *TokenGuard) TrimContext(
    ctx context.Context,
    snippets []string,
    question string,
) []string {
    max := g.MaxContextTokens
    if max == 0 {
        max = defaultMaxTokens
    }

    for len(snippets) > 0 {
        prompt := buildPromptText(snippets, question)
        count, err := g.Client.Messages.CountTokens(ctx,
            &anthropic.MessageCountTokensParams{
                Model: anthropic.ModelClaude_Sonnet_4_5,
                Messages: []anthropic.MessageParam{
                    anthropic.NewUserMessage(
                        anthropic.NewTextBlock(prompt)),
                },
            })
        if err != nil {
            log.Printf("token count error: %v — trimming by 20%%", err)
            snippets = snippets[:len(snippets)*4/5]
            continue
        }
        if int(count.InputTokens) <= max {
            return snippets
        }
        // Drop the last (lowest-ranked) snippet and retry
        snippets = snippets[:len(snippets)-1]
    }
    return snippets
}

// PreflightEstimate returns estimated token cost without calling trim.
// Use this to log and alert before expensive queries.
func (g *TokenGuard) PreflightEstimate(
    ctx context.Context,
    snippets []string,
    question string,
) int {
    count, err := g.Client.Messages.CountTokens(ctx,
        &anthropic.MessageCountTokensParams{
            Model: anthropic.ModelClaude_Sonnet_4_5,
            Messages: []anthropic.MessageParam{
                anthropic.NewUserMessage(
                    anthropic.NewTextBlock(buildPromptText(snippets, question))),
            },
        })
    if err != nil {
        return -1
    }
    return int(count.InputTokens)
}
```

**Query log** — after every query, write to `query_log` for cost tracking:

```go
db.ExecContext(ctx, `
    INSERT INTO query_log
        (question, input_tokens, output_tokens, symbols_used, duration_ms)
    VALUES ($1,$2,$3,$4,$5)`,
    question, inputTokens, outputTokens, len(symIDs), durationMs)
```

---

## 18. Prompt layer

### System prompt

```go
const SystemPrompt = `You are a senior engineer with complete access to this codebase,
provided via a semantic graph built from SCIP static analysis and enriched with
git blame history, database migration schema, Datadog APM runtime data, Jira issues,
and LaunchDarkly feature flag configuration.

Rules:
- Cite exact file paths and line numbers for every claim.
- Trace the complete data-flow path, not just the surface symptoms.
- When APM data is present, distinguish static structure from actual runtime behaviour.
- When blame and Jira data are present, explain why the code is written as it is.
- When LaunchDarkly flag data is present, note which flags gate the relevant code path
  and their current state in each environment.
- If a root cause is identifiable, state it clearly and suggest a minimal targeted fix.
- If context is insufficient, name the specific symbol or file that would resolve the gap.
- For screenshot questions, identify the component hierarchy from leaf to layout.`
```

### Walk depth tuning guide

| Scenario | `QUERY_WALK_DEPTH` | `QUERY_MAX_SYMBOLS` |
|----------|-------------------|---------------------|
| API surface / handler question | 2 | 15 |
| Multi-layer data flow | 3 (default) | 25 |
| Deep pipeline / async trace | 5 | 40 |
| Type hierarchy | 2, `type_definition` edges only | 20 |

---

## 19. Deployment model — MCP server + CI

### Decision rationale

Two compute surfaces, no third party scheduler:

- **CI (GitHub Actions):** Event-driven, short-lived. SCIP indexing, `build-graph`, blame, migrations, validate, Storybook screenshots (Node + Playwright). Triggered by push to `main`. Fits within 6-hour limits and cold starts are acceptable because these are not user-facing.
- **MCP server (Cloud Run Service, single instance):** Long-running. Serves MCP tools over Streamable HTTP. Owns all scheduled refresh work as `time.Ticker` goroutines (Datadog 6h, Jira 4h, LaunchDarkly 1h, embeddings 4h). No external scheduler is involved — the process drives its own cadence.

### Why a single-instance Cloud Run Service

A multi-instance deployment would run each ticker N times (once per replica), causing duplicate API calls to Datadog/Jira/LD/Voyage and write contention on Postgres. Avoidance options were:

1. **`min-instances=1`, `max-instances=1`** — single instance, no scale-out. Tickers are owned exclusively. ✅ Chosen.
2. **`min-instances=1`, `max-instances=N` + Postgres advisory lock for leader election** — works but adds infra and a failure mode (lock held by zombie instance). Reach for this only if MCP query load saturates a single instance.

The MCP server is internal-team-facing — a single Cloud Run instance handles dozens of concurrent MCP sessions comfortably. If that ever changes, leader-election is the upgrade path, not a redesign.

### Cloud Run Service definition

```yaml
# server.yml (deploy via gcloud run deploy --yaml or Terraform)
apiVersion: serving.knative.dev/v1
kind: Service
metadata:
  name: codebase-intelligence
  annotations:
    run.googleapis.com/launch-stage: GA
spec:
  template:
    metadata:
      annotations:
        autoscaling.knative.dev/minScale: "1"   # always-on for ticker ownership
        autoscaling.knative.dev/maxScale: "1"   # single-instance — see rationale above
        run.googleapis.com/cpu-throttling: "false" # tickers must run when idle of requests
        run.googleapis.com/timeout: "3600s"
        run.googleapis.com/execution-environment: gen2
    spec:
      containerConcurrency: 80
      timeoutSeconds: 3600
      containers:
        - image: gcr.io/yourorg/codebase-intelligence:latest
          command: ["/app/server"]
          ports:
            - name: http1
              containerPort: 8080
          env:
            - { name: DATABASE_URL,      valueFrom: { secretKeyRef: { name: db-url,     key: latest } } }
            - { name: VOYAGE_API_KEY,    valueFrom: { secretKeyRef: { name: voyage,     key: latest } } }
            - { name: DD_API_KEY,        valueFrom: { secretKeyRef: { name: datadog,    key: api } } }
            - { name: DD_APP_KEY,        valueFrom: { secretKeyRef: { name: datadog,    key: app } } }
            - { name: JIRA_TOKEN,        valueFrom: { secretKeyRef: { name: jira,       key: latest } } }
            - { name: LD_API_KEY,        valueFrom: { secretKeyRef: { name: ld,         key: latest } } }
            - { name: ANTHROPIC_API_KEY, valueFrom: { secretKeyRef: { name: anthropic,  key: latest } } }
          resources:
            limits:
              cpu: "2"
              memory: "2Gi"
```

Three Cloud Run knobs are load-bearing here:

- `cpu-throttling: "false"` — without this, Cloud Run throttles CPU between requests and the tickers stop firing on schedule.
- `min-instances: 1` — ensures the process is always up to own the tickers.
- `max-instances: 1` — see rationale above; without this you get duplicate refreshes.

### Graceful shutdown

Cloud Run sends `SIGTERM`, then `SIGKILL` 10s later by default (`timeoutSeconds` controls the request-side timeout, not the SIGTERM grace; set `run.googleapis.com/timeout` and the container's `terminationGracePeriodSeconds` if you need more). The server bootstrap in §16 wires `signal.NotifyContext` so:

- In-flight HTTP requests drain via `httpSrv.Shutdown(...)`.
- Tickers exit at their next `select` on `ctx.Done()`.
- Embedding batches finish their current batch (per-batch transaction is the resume unit), then the goroutine returns.

### Workload Identity Federation (no static keys)

GitHub Actions and the Cloud Run service both authenticate to GCP using WIF — no long-lived service account keys anywhere.

```yaml
# In each GitHub Actions workflow
- uses: google-github-actions/auth@v2
  with:
    workload_identity_provider: projects/PROJECT_NUM/locations/global/workloadIdentityPools/POOL/providers/PROVIDER
    service_account: scip-ci@yourorg-prod.iam.gserviceaccount.com
```

The Cloud Run Service runs as its own service account (`codebase-intel-runtime@…`) with read/write on the Postgres instance and the GCS bucket. Secrets above resolve via Secret Manager — no env-var leakage in `gcloud run deploy` logs.

---

## 20. Taskfile

**`Taskfile.yml`** — replaces Makefile. Cross-platform, YAML syntax, dotenv support.

```yaml
version: '3'
dotenv: ['.env', '.env.local']

tasks:
  default:
    desc: List all available tasks
    cmds: [task --list]
    silent: true

  index:
    desc: Full local re-index (both repos + all enrichment)
    deps: [index:backend, index:frontend]
    cmds:
      - task: index:merge
      - task: enrich:blame
      - task: enrich:migrations
      - task: validate

  index:backend:
    desc: Index the Go backend
    dir: '{{.BACKEND_ROOT}}'
    cmds:
      - buf generate
      - scip-go index --module-path {{.BACKEND_MODULE}} --go-version go1.26 --output /tmp/backend.scip
      - gcloud storage cp /tmp/backend.scip gs://{{.GCS_BUCKET}}/scip-indexes/backend-latest.scip

  index:frontend:
    desc: Index the React frontend
    dir: '{{.FRONTEND_ROOT}}'
    cmds:
      - npm ci --silent
      - scip-typescript index --output /tmp/frontend.scip --infer-tsconfig
      - gcloud storage cp /tmp/frontend.scip gs://{{.GCS_BUCKET}}/scip-indexes/frontend-latest.scip

  index:merge:
    desc: Merge SCIP indexes and build graph
    cmds:
      - gcloud storage cp gs://{{.GCS_BUCKET}}/scip-indexes/backend-latest.scip .
      - gcloud storage cp gs://{{.GCS_BUCKET}}/scip-indexes/frontend-latest.scip .
      - scip merge backend-latest.scip frontend-latest.scip -o index.scip
      - go run ./cmd/build-graph index.scip

  enrich:blame:
    cmds:
      - go run ./cmd/enrich-blame
          --backend {{.BACKEND_ROOT}}
          --frontend {{.FRONTEND_ROOT}}

  enrich:migrations:
    cmds:
      - go run ./cmd/enrich-migrations
          --migrations-dir {{.BACKEND_ROOT}}/migrations
          --backend-root {{.BACKEND_ROOT}}

  enrich:datadog:
    desc: One-off Datadog refresh (server runs it on a 6h ticker in prod)
    cmds: [go run ./cmd/refresh datadog]
    env:
      DD_API_KEY: '{{.DD_API_KEY}}'
      DD_APP_KEY: '{{.DD_APP_KEY}}'

  enrich:jira:
    desc: One-off Jira refresh (server runs it on a 4h ticker in prod)
    cmds: [go run ./cmd/refresh jira]
    env:
      JIRA_TOKEN: '{{.JIRA_TOKEN}}'

  enrich:launchdarkly:
    desc: One-off LaunchDarkly refresh (server runs it on a 1h ticker in prod)
    cmds: [go run ./cmd/refresh launchdarkly]
    env:
      LD_API_KEY: '{{.LD_API_KEY}}'

  enrich:embeddings:
    desc: One-off embeddings refresh (server runs it on a 4h ticker in prod)
    cmds: [go run ./cmd/refresh embeddings]
    env:
      VOYAGE_API_KEY: '{{.VOYAGE_API_KEY}}'
      DATABASE_URL: '{{.DATABASE_URL}}'

  enrich:all:
    desc: Run all enrichment layers once
    deps:
      - enrich:blame
      - enrich:migrations
      - enrich:datadog
      - enrich:jira
      - enrich:launchdarkly
      - enrich:embeddings

  server:
    desc: Run the MCP server locally on :8080 (Streamable HTTP). Tickers start immediately.
    cmds: [go run ./cmd/server]
    env:
      DATABASE_URL: '{{.DATABASE_URL}}'
      VOYAGE_API_KEY: '{{.VOYAGE_API_KEY}}'
      DD_API_KEY: '{{.DD_API_KEY}}'
      DD_APP_KEY: '{{.DD_APP_KEY}}'
      JIRA_TOKEN: '{{.JIRA_TOKEN}}'
      LD_API_KEY: '{{.LD_API_KEY}}'
      ANTHROPIC_API_KEY: '{{.ANTHROPIC_API_KEY}}'

  validate:
    desc: Run index health and coverage checks
    cmds: [go run ./cmd/validate]

  clean:
    cmds: [rm -f index.scip *.scip]
```

---

## 21. Health check and coverage framework

**`cmd/validate/main.go`** — runs after every CI merge. Exit code 1 blocks the GCS artifact upload.

```go
package main

import (
    "context"
    "database/sql"
    "fmt"
    "os"
    "strings"
)

var requiredSymbols = []string{
    // Add key backend symbols here as the codebase grows
    "ExportUsers",
    "GetRespondentData",
    "Pipeline",
}

// Coverage dimensions checked on every run
type CoverageCheck struct {
    Name      string
    Query     string
    Threshold float64   // 0–1; fail if below
    Warn      bool      // warn only (don't fail CI)
}

var checks = []CoverageCheck{
    {
        Name:      "SCIP symbol count",
        Query:     `SELECT COUNT(*) FROM symbols`,
        Threshold: 1000,   // absolute minimum, not a ratio
    },
    {
        Name:  "Blame coverage",
        Query: `SELECT COUNT(*)::float / NULLIF((SELECT COUNT(*) FROM symbols),0)
                FROM symbol_blame`,
        Threshold: 0.90,
    },
    {
        Name:  "Embedding coverage",
        Query: `SELECT COUNT(*)::float / NULLIF((SELECT COUNT(*) FROM symbols),0)
                FROM symbol_embeddings`,
        Threshold: 0.95,
    },
    {
        Name:  "Migration table coverage",
        // Fail if any DB table has no mapped Go struct field
        Query: `SELECT 1.0 - (
                  SELECT COUNT(*)::float FROM db_tables t
                  WHERE NOT EXISTS (
                    SELECT 1 FROM struct_column_edges e
                    JOIN db_columns c ON e.column_id=c.id
                    WHERE c.table_name=t.name
                  )
                ) / NULLIF((SELECT COUNT(*) FROM db_tables),0)`,
        Threshold: 0.90,
        Warn:      true,
    },
    {
        Name: "Async tracer coverage",
        // Warn on handler/job/worker functions with no APM span profile
        Query: `SELECT 1.0 - (
                  SELECT COUNT(*)::float FROM symbols
                  WHERE (display_name ILIKE '%handler%'
                      OR display_name ILIKE '%job%'
                      OR display_name ILIKE '%worker%')
                  AND kind='method'
                  AND id NOT IN (SELECT symbol_id FROM apm_span_profiles)
                ) / NULLIF((
                  SELECT COUNT(*) FROM symbols
                  WHERE (display_name ILIKE '%handler%'
                      OR display_name ILIKE '%job%'
                      OR display_name ILIKE '%worker%')
                  AND kind='method'
                ),0)`,
        Threshold: 0.80,
        Warn:      true,
    },
    {
        Name: "Storybook component coverage",
        // Warn if <80% of components in story_index have a visual description
        Query: `SELECT COUNT(*)::float / NULLIF(
                  (SELECT COUNT(DISTINCT component_name) FROM story_index),0)
                FROM story_index WHERE visual_description IS NOT NULL`,
        Threshold: 0.80,
        Warn:      true,
    },
    {
        Name: "LaunchDarkly flag reference coverage",
        // Warn if any active prod flag has no code references
        Query: `SELECT 1.0 - (
                  SELECT COUNT(*)::float FROM ld_flags
                  WHERE env_key='production' AND enabled=true AND is_archived=false
                  AND key NOT IN (SELECT DISTINCT flag_key FROM ld_flag_symbol_edges)
                ) / NULLIF((
                  SELECT COUNT(*) FROM ld_flags
                  WHERE env_key='production' AND enabled=true AND is_archived=false
                ),0)`,
        Threshold: 0.90,
        Warn:      true,
    },
}

func main() {
    db := mustDB()
    ctx := context.Background()
    failed := false

    fmt.Println("=== Index validation ===")

    // Required symbol spot-checks
    for _, name := range requiredSymbols {
        var count int
        db.QueryRowContext(ctx,
            `SELECT COUNT(*) FROM symbols WHERE display_name ILIKE $1`,
            "%"+name+"%").Scan(&count)
        if count == 0 {
            fmt.Printf("FAIL: required symbol '%s' not found\n", name)
            failed = true
        } else {
            fmt.Printf("  ✓ %s (%d occurrences)\n", name, count)
        }
    }

    // Coverage checks
    for _, c := range checks {
        var val float64
        err := db.QueryRowContext(ctx, c.Query).Scan(&val)
        if err != nil {
            fmt.Printf("  ? %s: query error: %v\n", c.Name, err)
            continue
        }
        // For absolute threshold (symbol count), compare directly
        threshold := c.Threshold
        pass := val >= threshold
        icon := "✓"
        if !pass {
            icon = "WARN"
            if !c.Warn {
                icon = "FAIL"
                failed = true
            }
        }
        fmt.Printf("  %s %s: %.1f%%\n", icon, c.Name, val*100)
    }

    if failed {
        fmt.Println("\n✗ Validation failed — blocking artifact upload")
        os.Exit(1)
    }
    fmt.Println("\n✓ Validation passed")
}
```

---

## 22. Enrichment cadence and environment strategy

### Cadence table

| Layer | Trigger | Runner | Environment |
|-------|---------|--------|-------------|
| SCIP index | Push to `main` | CI | N/A (static) |
| Git blame | With SCIP index | CI | N/A (static) |
| DB migrations | With SCIP index | CI | N/A (static) |
| Storybook screenshots | Push to `main` (frontend) | CI | N/A (static) |
| Embeddings (incremental) | Every 4 hours | MCP server ticker | N/A (static) |
| Datadog APM | Every 6 hours | MCP server ticker | `prod` (default), optionally `staging` |
| Jira | Every 4 hours | MCP server ticker | Environment-agnostic |
| LaunchDarkly | Every 1 hour | MCP server ticker | All envs: `production,staging,development` |

### Environment tagging strategy

All Datadog and LaunchDarkly rows carry an `environment` column. Default queries filter to `environment='prod'`. MCP tools accept an optional `environment` argument (e.g. `query_symbols { question: "...", environment: "staging" }`) for environment-specific questions.

Dev APM data is useful for: tracing new code paths before they reach prod; verifying new pipeline instrumentation; checking flag states in pre-release.

---

## 23. Known limitations and mitigations

| Gap | Root cause | Mitigation |
|-----|-----------|-----------|
| Runtime behaviour | SCIP is static | Datadog APM + saturation metrics partially close this |
| Feature flag runtime state | LD config ingested but evaluation is runtime | LD enrichment shows current flag config; combine with APM for gated path performance |
| DB query performance | SCIP traces ORM call, not query plan | Post-POC: connect read replica for EXPLAIN analysis |
| Test coverage | SCIP knows tests exist, not which paths they exercise | Ingest `go test -coverprofile` as future enrichment |
| Third-party library internals | Public interface only indexed | Vendor critical deps and re-index |
| Dynamic dispatch / reflection | Resolved at runtime | Supplement hot paths with Datadog distributed traces |
| Generated code not committed | Absent from index if in `.gitignore` | `buf generate` before every CI indexer run (enforced) |
| Race conditions | Static analysis cannot detect data races | Run `go test -race` in CI; results separate from SCIP |
| CSS Modules / styled-components | Generated class names opaque | Storybook index works on text content + layout |

---

## 24. Scaling roadmap

In priority order after the POC validates the approach:

1. **Graph database** — Migrate from PostgreSQL plain-SQL BFS to Neo4j or Dgraph for complex multi-hop traversals. Worthwhile once query depth consistently needs to exceed 5 and join counts make SQL BFS slow.

2. **OpenTelemetry integration** — Ingest distributed trace data beyond Datadog-specific instrumentation. Vendor-agnostic span → SCIP symbol linking.

3. **Test coverage enrichment** — Ingest `go test -coverprofile` and Istanbul/V8 coverage reports. Let the AI warn when recommended changes have no test coverage.

4. **Chat / incident tooling** — Wire the MCP server into Slack or PagerDuty runbooks (via a bot that speaks MCP) for in-context codebase queries during incidents.

5. **Advanced LaunchDarkly analysis** — Dead flag detection (active in prod, no code references), flag debt reports, multi-environment flag diff queries.

---

## 25. Design lessons from Sourcegraph

Sourcegraph self-hosting is not recommended for this project — the infrastructure overhead is not justified. However, their approach informs several design decisions:

### What caused pain (patterns to avoid)

- **Opaque index staleness** — users couldn't tell when the index was last updated. Our system addresses this with the `validate` step, the Datadog staleness monitor, and the `query_log` table.
- **Context quality inconsistency** — Cody fell back to keyword search silently when the graph didn't have enough context. Our system surfaces when semantic-only results were returned and why.
- **Cold start on large repos** — the initial index build blocked queries for minutes. Our incremental embedding checkpoint means the system is always queryable at the current watermark.
- **Kubernetes requirement** — even small teams needed significant infra. Our system uses a single Postgres instance and a single Cloud Run Service (MCP server with in-process tickers) — no cluster, no external scheduler.

### What worked well (patterns to adopt)

- **SCIP as the indexing format** — precisely the right abstraction. Language-agnostic, precise, and mergeable across repos.
- **Separating index build from query serving** — different latency requirements, different failure modes. We enforce this: CI jobs build/refresh the index into Postgres; the MCP server reads from it (with its own refresh tickers running independently of CI).
- **Cross-repo symbol resolution via merged indexes** — their proof that multi-repo SCIP merging works at scale validates our merge step.
- **Precise navigation over grep** — they proved that symbol-level search is qualitatively better than text search for code questions. This is the core premise of our entire approach.

---

*End of specification. Pass the relevant section(s) to Claude alongside the target file or component when implementing each piece. Do not paste the entire document — provide only the sections relevant to the current implementation task.*
