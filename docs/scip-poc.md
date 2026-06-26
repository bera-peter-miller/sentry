# SCIP Proof of Concept — Findings

**Status:** ✅ Successful (2026-05-22)
**Scope:** validate that scip-go produces a usable SCIP index for rocket, and that a Go program in vortex can consume it.
**Companion doc:** [scip-design-notes.md](./scip-design-notes.md) — conceptual implications.

---

## Executive summary

- scip-go indexed all of rocket in 6.7 seconds — 1,468 documents, 714,386 occurrences, 129,238 local symbol definitions, 64 MB output.
- Proto/Twirp-generated code is fully indexed (top packages include `rpc/metrics/v2`, `rpc/allocation/v2`, etc.).
- Go 1.26 source compiles and indexes cleanly with `--go-version=go1.26`; stdlib symbols resolve.
- `cmd/scip-probe` in vortex consumes the index via `github.com/sourcegraph/scip/bindings/go/scip` and answers real questions: "who calls `IAudiencesRepository.Search`?" returns 4 exact `file:line:col` references in <100 ms.
- Several spec corrections needed before the §6 CI workflow can be built (install paths, CLI flags). All listed below.
- **Postgres covered by spec; Elasticsearch needs a small additional enrichment module that the spec doesn't have today.**

---

## The five-step validation

### Step 1 — Install tooling

```bash
go install github.com/scip-code/scip-go/cmd/scip-go@latest
go install github.com/sourcegraph/scip/cmd/scip@v0.6.1
```

Results:
- `scip-go` 0.2.6 installed from `github.com/scip-code/scip-go` (the module was renamed away from `sourcegraph/scip-go`; spec is stale on this).
- `scip` CLI pinned to v0.6.1 because v0.7.1 has `replace` directives in its `go.mod` that block `go install`. Pin or use a binary release until upstream fixes.
- Both tools require Go ≥ 1.25.0. Toolchain auto-resolves; you have system Go 1.26.0.

### Step 2 — Regenerate proto/Twirp code

```bash
cd /Users/jamalcole/projects/rocket && buf generate
```

Result: clean run, one file regenerated (`rpc/brandscape/v2/brandscape.pb.go`), `go build ./...` continues to pass. This step is mandatory before indexing — generated symbols must be present in source for the type checker to see them.

### Step 3 — Index rocket

```bash
cd /Users/jamalcole/projects/rocket && scip-go index \
  --module-path github.com/bera/rocket \
  --go-version go1.26 \
  --output backend.scip
```

Results:
- 319 packages visited, 8,064 implementation relationships, 6.7 s wall time.
- Output: `/Users/jamalcole/projects/rocket/backend.scip` (64 MB).
- Tool metadata captured in the index itself (`scip-go 0.2.6`, exact args, project root).

### Step 4 — Inspect with scip CLI

```bash
scip stats --from backend.scip
```

Headline numbers:
- 1,468 documents
- 714,386 occurrences (symbol references)
- Largest single document: 12.9 MB (likely a generated proto file)
- Document size 99th percentile: ~636 KB
- Occurrence-count 99th percentile: 6,000 per document

Sanity-check via `scip print --json backend.scip` confirmed:
- Internal rocket symbols present (e.g., `github.com/bera/rocket/rpc/ai/EchoRouter`)
- External implementation edges work (e.g., `*allocationServiceServer` implements `echo.Echo`)
- Generated `rpc/*/*.twirp.go`, `*.pb.go`, and hand-written `services/*` all present in the document list

### Step 5 — Build vortex consumer

Created `cmd/scip-probe/main.go` (~160 lines). Two subcommands:

```bash
go run ./cmd/scip-probe stats   <index.scip>
go run ./cmd/scip-probe callers <index.scip> <symbol-substring>
```

Dependencies added to vortex `go.mod`:
- `github.com/sourcegraph/scip` v0.6.1
- `google.golang.org/protobuf` v1.36.11

Toolchain: vortex bumped from Go 1.24.0 → 1.24.1 (minimum required by the scip bindings).

---

## What `scip-probe` does today

### `stats` subcommand

Prints metadata, totals, top 10 packages by local-symbol count, top 5 most-referenced global symbols (local symbols filtered out).

Sample output against rocket:

```
=== metadata ===
  project_root: file:///Users/jamalcole/projects/rocket
  tool:         scip-go 0.2.6
  args:         index --module-path github.com/bera/rocket --go-version go1.26 --output backend.scip

=== totals ===
  documents:        1468
  occurrences:      714386
  local symbols:    129238
  external symbols: 26

=== top 10 packages by local-symbol count ===
    4135  github.com/bera/rocket/services/graph
    2335  github.com/bera/rocket/rpc/metrics/v2
    2039  github.com/bera/rocket/rpc/allocation/v2
    2021  github.com/bera/rocket/services/graph/models
    1747  github.com/bera/rocket/rpc/ai
    1523  github.com/bera/rocket/rpc/entitlement/v2
     900  github.com/bera/rocket/rpc/audiences/legacy
     867  github.com/bera/rocket/rpc/audiences/v2
     859  github.com/bera/rocket/rpc/compat/v1
     767  github.com/bera/rocket/rpc/brandscape/v2

=== top 5 most-referenced global symbols ===
   12901  `github.com/99designs/gqlgen/graphql`/                (gqlgen — GraphQL runtime)
   11619  `context`/                                            (Go stdlib)
   10520  `context.Context#`                                    (Go stdlib)
    5384  `github.com/twitchtv/twirp`/                          (RPC framework)
    5015  `google.golang.org/protobuf/runtime/protoimpl`/       (proto runtime)
```

These confirm: scip-go is correctly indexing rocket's proto-generated and hand-written code; the dependency structure (gqlgen + twirp + stdlib + protobuf) is exactly what you'd expect from this codebase.

### `callers` subcommand

Substring-match against SCIP symbol strings. For each matching symbol, prints the definition site plus every reference with `file:line:col`. Filters out the definition occurrence so what you see are *uses*, not the declaration site repeated.

Sample query — "where is `IAudiencesRepository.Search` called?":

```
$ go run ./cmd/scip-probe callers backend.scip 'AudiencesRepository#Search'

matched 1 symbol(s) with pattern "AudiencesRepository#Search"

== `github.com/bera/rocket/data/sds/internal/audiences`/IAudiencesRepository#Search. ==
  defined at: data/sds/internal/audiences/repository.go:18:2
  data/sds/internal/audiences/repository_test.go:938:21
  services/audiences/internal/repository/update.go:302:19
  services/audiences/internal/repository/validate.go:65:32
  services/audiences/internal/repository/validate.go:171:20
  (4 references)
```

Notes for users of the tool:
- Patterns are simple substring matches against the full SCIP symbol string.
- The `.` in Go source becomes `#` in SCIP symbol strings (type/member separator). So `Type.Method` is queried as `Type#Method`.
- To anchor to a package boundary, include a backtick: `` 'audiences`/AudiencesRepository#Search' `` matches only symbols whose package descriptor ends with `audiences`.
- Local symbols (function parameters, locals) use the format `local <N>` and are scoped per-document — they're filtered out of the `stats` top-references output to reduce noise.

---

## Spec corrections — apply to `docs/scip-ai-architecture-spec.md`

These were validated against scip-go v0.2.6 and scip v0.6.1 as of 2026-05-22. The spec was written before the indexer was renamed and the CLI was redesigned.

### §3 (Technology stack table)

| Row | Current | Corrected |
|---|---|---|
| Go indexer install path | (implicit `github.com/sourcegraph/scip-go`) | `github.com/scip-code/scip-go` |
| Primary language | "Go ≥ 1.22" | "Go ≥ 1.25" (required by scip-go v0.2.6) |

### §6 (SCIP indexing pipeline)

**Line ~529 (backend CI: install scip-go):**

```diff
-go install github.com/sourcegraph/scip-go/cmd/scip-go@latest
+go install github.com/scip-code/scip-go/cmd/scip-go@latest
```

**Lines ~533–536 (backend CI: index command):** the entire invocation needs to be rewritten. scip-go is now subcommand-based, and `--module-name` was renamed to `--module-path`.

```diff
-scip-go \
-  --module-name ${{ vars.BACKEND_MODULE }} \
-  --output backend.scip
+scip-go index \
+  --module-path ${{ vars.BACKEND_MODULE }} \
+  --go-version go1.26 \
+  --output backend.scip
```

The `--go-version` flag is what tells scip-go which Go stdlib symbol IDs to emit. Without it the indexer defaults to `go1.24.0`, which produces stdlib references that won't join with a separately-indexed Go 1.26 stdlib in the DB.

**Line ~663 (merge job: install scip CLI):**

```diff
-go install github.com/sourcegraph/scip/cmd/scip@latest
+go install github.com/sourcegraph/scip/cmd/scip@v0.6.1
+# v0.7.1 contains replace directives in go.mod that block `go install`.
+# Pin to v0.6.1 or switch to a brew/release-binary install until upstream resolves.
```

### §3 (Go dependencies)

The SCIP Go bindings come from `github.com/sourcegraph/scip` (v0.6.1) — *not* the renamed `scip-code/scip` path. The library and the CLI ended up on different release tracks during the rename. The vortex `go.mod` currently uses the `sourcegraph/scip` path; matches the spec but worth annotating that the CLI install differs from the library import.

### Toolchain note (new addition)

Add a callout: scip-go requires Go ≥ 1.25.0. CI workflows that pin `go-version: '1.22'` will fail at install time. Recommend `go-version: '1.25'` or later in `actions/setup-go`.

---

## Limitations & known issues

These were observed during the POC. None blocked validation, but each will surface again later in the project.

1. **Reflection is invisible.** Anything that dispatches via `reflect.MethodByName` or string keys won't appear in the static call graph. Affects ORM-style code, registry patterns, etc.

2. **Interface dispatch resolves to the interface, not the concrete type.** A call `r.Search(...)` where `r io.Reader` produces an edge to `io.Reader.Read`, not `(*os.File).Read`. To answer *"what concrete types satisfy this?"* requires reading the SCIP `Relationship` records (`IsImplementation: true`) — a separate code path from occurrences. `scip-probe` doesn't expose that yet.

3. **Generics elide type parameters.** All instantiations of a generic function point to the same symbol. Fine for cross-reference, lossy for type-specific reasoning.

4. **Build errors silently produce partial indexes.** scip-go uses `go/packages`, which means any compile error in a package produces incomplete type info for that package. The `go build ./...` precondition catches this. CI workflows must fail the index step if `go build` failed.

5. **No Go 1.26 stdlib index exists yet.** scip-go emits stdlib symbol IDs for Go 1.26 (we verified `context.Context#` resolves), but until someone indexes the Go 1.26 stdlib *itself* and uploads it to the eventual database, stdlib xrefs will be one-sided. The spec's §6 doesn't currently include a stdlib-indexing step. Sourcegraph maintains pre-built stdlib indexes; we may be able to pull one when 1.26 is available.

6. **Dynamic SQL/ES queries are opaque.** String-literal `db.QueryContext("SELECT ... FROM users ...")` calls index as calls to `QueryContext` only — the SQL inside is just a string. Same for ES query DSLs built in code. This is the gap that schema enrichments (§9) and APM traces (§10) close. See [scip-design-notes.md](./scip-design-notes.md) for the ES/DB analysis.

7. **`scip-probe` is single-purpose today.** It does `stats` and `callers`. The other useful queries — `impls` (what implements X), `definition` (where is X declared), `hot` (most-referenced symbols in a given module), `dead` (defined but never referenced) — are all small additions on top of the same `*scip.Index` it already loads.

---

## Recommended next steps

In order of leverage, not chronology:

1. **Apply the spec corrections above** to `docs/scip-ai-architecture-spec.md` before anyone tries to implement §6's CI workflow. Half a day's effort to spare future-you a confusing debug session.

2. **Add `impls` to `scip-probe`.** Reading `Relationship` records is ~40 lines of Go. Answers "what types satisfy this interface?" — the second-most-useful query after `callers`. Together they cover ~80% of code-intelligence questions.

3. **Wrap `scip-probe` in a minimal MCP server.** The spec's §16 (MCP server with `query_symbols`, `find_callers`, etc.) is mostly the same query surface we have today. A `stdio` MCP server that loads `.scip` at startup and exposes 3–4 tools is ~150 lines. Skips Postgres entirely for now; addresses 80% of the spec's value with 10% of the build.

4. **Validate Elasticsearch instrumentation before relying on it.** Rocket's `globals/es.go` constructs `*elasticsearch.Client` without dd-trace-go's ES contrib, so ES requests are not currently appearing in Datadog as ES-typed spans. One-line fix in the client constructor (see [scip-design-notes.md](./scip-design-notes.md) §4). Run the Datadog probe before and after to confirm.

5. **Postgres path: implement spec §9 (migrations enrichment) on top of the current index.** The migration-parser + struct-tag scanner is well-scoped, doesn't depend on the MCP server or APM, and gives immediate value for "what code references this column?" queries.

6. **ES path: add a sixth enrichment module the spec doesn't currently have.** Estimated ~300 lines of Go (see [scip-design-notes.md](./scip-design-notes.md)). Doable after migrations enrichment lands and the join pattern is proven.

7. **Skip Postgres-as-backing-store until queries justify it.** The merge job, schema, pgvector — all warranted *eventually*, but the POC suggests the static index alone answers a meaningful fraction of useful questions. Build the MCP server against a `.scip` file first; introduce Postgres when a query *requires* persistence or cross-repo join that doesn't fit in memory.

---

## Artifacts produced by the POC

| Path | What |
|---|---|
| `/Users/jamalcole/projects/rocket/backend.scip` | 64 MB SCIP index of rocket as of HEAD on 2026-05-22. Not in git. |
| `vortex/cmd/scip-probe/main.go` | The Go reader. ~160 lines. Two subcommands. |
| `vortex/go.mod` | Updated with `github.com/sourcegraph/scip` v0.6.1 + `google.golang.org/protobuf` v1.36.11. Toolchain bumped to Go 1.24.1. |
| `vortex/docs/scip-poc.md` | This document. |
| `vortex/docs/scip-design-notes.md` | Conceptual companion. |
