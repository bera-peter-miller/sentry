# SCIP Design Notes

Conceptual companion to [scip-poc.md](./scip-poc.md). Captures what we learned about SCIP's strengths, limits, and implications for the rest of the architecture spec — not as proven facts from the POC, but as design thinking that should inform future decisions.

## Contents
1. [What SCIP understands, and how](#1-what-scip-understands-and-how)
2. [The gap between navigation and answers](#2-the-gap-between-navigation-and-answers)
3. [How the spec's enrichments close the gap](#3-how-the-specs-enrichments-close-the-gap)
4. [The database/ES story](#4-the-databasees-story)
5. [Architectural legibility as a paradigm](#5-architectural-legibility-as-a-paradigm)
6. [Implications for rocket](#6-implications-for-rocket)

---

## 1. What SCIP understands, and how

SCIP itself is a serialization format — a protobuf schema for documents, occurrences (symbol + range + role bits), symbols, and relationships. It contains no language semantics. Any tool can emit SCIP for any language.

The understanding lives in the *indexer*. For Go that's scip-go, which uses `golang.org/x/tools/go/packages` under the hood. That library:

1. Invokes `go list` to enumerate packages (respects `go.mod`, build tags, toolchain).
2. Parses each `.go` file with `go/parser` into ASTs.
3. Runs `go/types` — **the same type checker the Go compiler uses** — to produce `types.Object` for every identifier.

After type-checking, scip-go encodes each `types.Object` into a deterministic SCIP symbol string per the SCIP grammar:

```
scip-go gomod <module> <version> `<package>`/<Type>#<member>.
                                  ─────────────┬─────────────
                                       descriptor suffixes:
                                          /  namespace
                                          #  type
                                          .  term (field/var/fn/method)
                                          () method signature
                                          )  parameter
```

Every reference to the same `types.Object` — across files, across packages — encodes to the same string. At query time you do nothing but string equality.

**Why this beats grep:**
- Type-aware, not text-aware. The same name on different types produces different symbol strings.
- Cross-file resolution is guaranteed correct (no false positives from comments, strings, dead branches).
- Generated code (proto, Twirp) is real Go to the type checker, so it indexes identically to hand-written code.

**Why this is the right primitive for AI:**
- LLMs grepping a codebase burn tokens disambiguating fuzzy text matches. SCIP gives them typed, exact answers in one query.
- The static graph turns a flat text corpus into a navigable structure. Each node is a symbol; each edge is a reference or implementation.

---

## 2. The gap between navigation and answers

SCIP answers **navigation queries** precisely:

- "Every place that calls `Search`."
- "Every type that implements `IAudiencesRepository`."
- "Every transitive reference reachable from `ExportUsers`."
- "What's the blast radius of renaming this field?"

SCIP alone **cannot** answer queries that depend on information outside the source code:

- *Which* of `Search`'s 4 callers produced the wrong row in production? (needs runtime data)
- *Why* was this conditional added — defensive code or a real constraint? (needs intent/history)
- Was this bug introduced by last Tuesday's migration, or has it been latent for months? (needs timeline)
- Does this field actually reach the failing output, or get dropped in a serializer? (needs dataflow)

The static graph is *necessary but not sufficient* for bug-fixing. It's a navigation primitive, not an answer engine.

**The mental model worth internalizing:** SCIP doesn't tell Claude what to do. It turns a 50,000-file codebase from "a flat text corpus Claude has to grep" into "a graph Claude can traverse with O(1) symbol lookups." That makes every other question — runtime, historical, semantic — tractable, because each enrichment can index against the same symbol space.

---

## 3. How the spec's enrichments close the gap

Each enrichment in spec §8–§13 answers a different class of question SCIP can't:

| Enrichment | The class of question it answers |
|---|---|
| Datadog APM (§10) | "Which code path actually ran for this request, and how long did each hop take?" — overlays real traces onto the static graph. |
| git blame (§8) | "When was this line written, by whom, in what PR?" — adds time + intent. |
| Jira (§11) | "What ticket motivated this code?" — business context, often the real "why". |
| DB migrations (§9) | "Which Go field maps to which DB column, and when did either change?" — bridges code↔schema. |
| LaunchDarkly (§12) | "Which branches are reachable only when flag X is on in prod?" — adds runtime config to dead-code analysis. |
| Embeddings (§13) | "Find code that resembles what I'm describing semantically, even if names don't match" — bridges natural language → symbols. |
| Storybook screenshots (§14) | "Which React component is the thing in this UI screenshot?" — bridges visual↔code. |

### Worked example: the spec's `user_role` CSV-export bug

> *"Why is the `user_role` column missing from the CSV export in the `ExportUsers` Twirp endpoint?"*

Hop-by-hop:

1. **`query_symbols("ExportUsers")`** → SCIP finds the Twirp handler.
2. **`walk_graph` downstream from `ExportUsers`** → SCIP traces calls: `ExportUsers` → `buildUserRow` → `csv.Write`. ~6 functions in the export pipeline.
3. **`query_symbols("User#")`** in the users package → SCIP lists every field on `User`. `user_role` is there.
4. **`find_callers("User#user_role")`** → SCIP returns every place the field is read. `buildUserRow` is *not* one of them. **This is the bug, located in <1 second.**
5. **`enrichment_blame("User#user_role")`** → blame says the field was added two weeks ago in PR #4521.
6. **`enrichment_migrations`** → migration `0042_add_user_role.sql` ran in the same PR. So the field is real in the DB.
7. **`enrichment_blame("services/users/export.go:csv-columns")`** → CSV column list last modified 6 months ago. **Confirms: the export was never updated for the new column.**
8. **LLM synthesizes**: "Add `user_role` to `buildUserRow` at `services/users/export.go:163`, following the existing pattern. Original field-adding PR: #4521."

SCIP alone gets to step 4 — already a 1000× narrowing of the search space versus grep. Blame + migrations supply the *story* (why the bug exists, what changed when). The LLM threads them together at the seams.

---

## 4. The database/ES story

This is the longest section because it's where the spec has gaps, and rocket cares.

### What static SCIP captures about DB code, regardless of store

Anything that's a Go function call, type, or field — fully indexed. That means:
- Every call to `db.QueryContext`, `db.ExecContext`, `pgxpool.Pool.Query`, etc.
- Every call to `client.Search()`, `client.Index()`, `client.Bulk()` on `go-elasticsearch`.
- Every ORM repository struct and its methods.
- Every Go struct modeling a row/document (`User`, `Audience`) and references to its fields.

"Where does our code touch Postgres / Elasticsearch?" is answerable today with no enrichment — `find_callers` on the driver entry points.

### What static SCIP cannot capture

The database semantics are hidden in **opaque strings**:
- `db.QueryContext(ctx, "SELECT id, email FROM users WHERE org_id = $1", orgID)` — SQL is a string literal.
- `client.Search().Index("audiences").Query(elastic.NewTermQuery("brand_id", id))` — index and field names are string args.
- Struct-tag-driven mappings (`db:"user_role"`, `json:"brand_id"`) — reflection metadata, invisible to `go/types`.

To bridge this, you parse those strings *outside* SCIP and join back to the symbol graph by file:line.

### Postgres — covered by spec §9

The migrations parser reads `migrations/*.sql`, extracts every `CREATE TABLE` / `ALTER TABLE`, and emits **schema nodes** into the same database as the SCIP graph: `users` table, `users.email` column, type, when added, in which migration. Then a join layer:

- A struct-tag scanner over Go code finds `db:"email"` annotations → links `User.Email` symbol ↔ `users.email` column.
- For raw SQL: a SQL parser over string-literal arguments to `QueryContext` extracts referenced tables/columns. Heuristic for dynamic SQL, perfect for static.
- For sqlc/ent codegen output: the mappings already exist in generated code; index them directly.

Result: `User.Email` (SCIP) ←→ `users.email` (schema) ←→ migration `0017_add_email.sql:14` (history). The graph walk for "drop this column, what breaks?" becomes one extra edge to follow.

### Elasticsearch — **not in the spec**, but mechanically the same

No `CREATE INDEX` migration artifact exists for ES, which is why the spec skipped it. But the same join works with two adjustments:

1. **Source of truth for the schema.** Options: (a) JSON file in the repo with index mappings, (b) live introspection — hit ES at index time and fetch `_mapping` for every index, (c) extract from code by walking `IndicesCreate` / `PutMapping` builder calls in Go.

2. **Field-name extraction from query builders.** `elastic.NewTermQuery("brand_id", id)` — field name is the first string arg. An AST pass over Go code can collect every `(field-name, call-site)` pair from the well-known builder constructors. ES query DSL is JSON, but the Go builder API is structured — every field reference is a function argument, fully readable by `go/ast`.

That yields the same join: `Audience.BrandID` (SCIP) ←→ `audiences.brand_id` (ES field, derived from builder args) ←→ all reads/writes via `IndicesCreate` / `Search` calls.

**Estimated cost:** ~300 lines of Go in a new `internal/enrichment/elasticsearch/` package, mirroring `internal/enrichment/migrations/` from spec §9.

### The runtime equalizer: APM (§10)

The most robust path. `dd-trace-go` instruments **both** the Postgres driver and the Elasticsearch client. Every DB call in prod produces a span tagged with:
- SQL text or ES query body
- Table/index name
- Parent span (i.e., which application function issued the call)
- Latency, error status, trace_id

The APM enrichment in the spec already joins spans to SCIP symbols by resource name. Even where static parsing fails (dynamic SQL, computed index names like `fmt.Sprintf("audiences-%s", tenant)`), **the runtime trace tells you what actually ran**. For debugging questions, that's usually more valuable than the static parse anyway — you don't care about all *possible* queries, you care about the one that produced the bug.

### Rocket-specific: ES is not currently traced

`globals/es.go:31` constructs the client like this:

```go
es, err = elasticsearch.NewClient(esConfig)
```

`esConfig.Transport` is set only for local/test (to disable TLS verification). In every other environment it falls back to the default `http.Transport`, which dd-trace-go doesn't auto-instrument. **So ES requests today go out as plain HTTP, untraced.** The Datadog probe would return zero ES-typed spans.

Wiring it up is one block in `globals/es.go`:

```go
import estrace "gopkg.in/DataDog/dd-trace-go.v1/contrib/elastic/go-elasticsearch.v8"

esConfig.Transport = estrace.NewRoundTripper(
    estrace.WithServiceName("rocket-elasticsearch"),
)
```

After that, every request from any caller of `NewElasticSearchClient` becomes a traced span automatically — index name, query body, parent span, latency. The application code that issues queries doesn't change.

### What still doesn't work

Be skeptical here — real edges remain:
- **Computed strings**: `fmt.Sprintf` index names, query builders driven by config — static analysis misses; APM catches.
- **Reflection-based ORMs**: runtime tag introspection to build queries — static field-to-column mapping works (via the struct tags themselves), but query routing is opaque to SCIP.
- **Cross-store data flow**: "data written to PG → CDC → Kafka → indexed into ES" — none of the layers know about each other statically. Would need pipeline topology as another enrichment, or accept that this is what humans/LLMs reason about across hops.
- **Schema drift between code and prod**: if live ES mapping disagrees with what code expects, only live introspection finds it.

---

## 5. Architectural legibility as a paradigm

The biggest *non-technical* finding from the POC discussion: there's a name worth giving to what the spec is implicitly optimizing for.

**Architectural legibility:** the degree to which an architecture's intent is encoded in artifacts a tool (or LLM) can read, not in tribal knowledge. The more architectural knowledge lives outside the indexable surface — heads, Slack DMs, retro notes, deprecated wikis — the harder every query gets, no matter how good the SCIP graph is.

There's no canonical "LLM-friendly architecture" textbook yet, but the patterns that emerge consistently:

### Six paradigms that improve legibility

**1. Encode architectural decisions as code, not configuration.**
- DI via explicit constructors (Wire, Fx, or plain `main.go` wiring), not runtime service registries.
- Schemas as committed files — SQL migrations, ES mapping JSON, proto definitions.
- Cross-system contracts as IDLs (protobuf, OpenAPI). Same `.proto` generates server + client → SCIP merge joins on the generated symbols.
- Feature flags at typed call sites (`flags.IsEnabled(ctx, FlagNewExport)`), not string lookups.

Pattern: anything in static code is queryable; anything resolved at runtime by string is opaque.

**2. Types as architectural boundaries.**
A "stringly-typed" codebase (`map[string]any` between layers) is invisible to SCIP even when SCIP indexes it perfectly. Domain types (`UserID`, `AudienceID`), repository interfaces per aggregate, distinguished read vs. write interfaces — all make the architecture self-documenting.

**3. Hexagonal / ports-and-adapters.**
The architectural style that aligns best with code intelligence:
- **Ports** (Go interfaces) are the navigable surface — `AudiencesRepository`, `EventPublisher`, `CacheLayer`. SCIP lists them instantly.
- **Adapters** (`postgresAudiences`, `esAudiences`, `mockAudiences`) are implementation details. SCIP `Relationship` records connect adapters back to ports.
- *"How does X talk to ES?"* becomes: find the port → find the ES adapter → find callers.

**4. Architecture Decision Records (ADRs) in the repo.**
Numbered markdown under `docs/adr/`. Each records the decision, why, and consequences. ADRs are indexable by embeddings, git-blameable, linkable from code (`// see: docs/adr/0007-eventual-consistency.md`). They do what Jira *should* do but doesn't: keep architectural rationale **adjacent to code, version-controlled, surviving employee turnover and Jira migrations**.

**5. Package-level documentation as architectural anchor.**
Go's `doc.go` convention used well. Not "this package contains audience-related code" (worthless), but a paragraph describing role and dependencies:

> Package audiences provides read/write access to audience definitions. Writes go to Postgres (source of truth) and asynchronously denormalize to Elasticsearch via the events pipeline. Reads come from ES for filterable list queries and from Postgres for canonical lookups by ID.

Embeddings + literal search both pick this up. Any query touching anything in `services/audiences/` retrieves this as context. One paragraph per package replaces dozens of Jira spelunks.

**6. Conventions as inverted indexes.**
Strong naming/layout conventions become free filtering: all Twirp services in `rpc/<svc>/v<N>/`, all migrations `NNNN_description.sql`, all event handlers contain a known suffix, all flag definitions in one file. Conventions enforced by lint/CI persist; ad-hoc conventions drift.

### The tradeoff with enrichment

| Approach | Cost | Strength |
|---|---|---|
| **High legibility, low enrichment** | Discipline in coding standards up front | Cheap, accurate queries; benefits every tool, not just this system |
| **Lower legibility, high enrichment** | Build/maintain the full §8–§13 stack | Recovers queryability from legacy code without rewriting |

In practice you do both. The spec's enrichments are essentially *"recover architectural intent from sources outside the static graph."* Each one exists because some legibility is missing from the code itself. Investing in legibility on the front end is leverage — it makes every future query cheaper, including ones you haven't thought of yet.

### The meta-paradigm

**Code intelligence isn't just a query tool — it's a feedback signal on architecture.** Every query that's hard for the LLM is a query that's hard for a new engineer too. The right way to use Vortex once it's running is not just to answer questions, but to *notice which questions are hard* and treat those as architectural debt indicators.

---

## 6. Implications for rocket

Rocket already does several things well:
- Proto-driven IDLs (cross-repo join works out of the box).
- Strong package layout (`services/`, `rpc/`, `data/`).
- Repository-style data access (`IAudiencesRepository` is already a port).
- SQL migrations as files.

Where the leverage is highest:

| Investment | Effort | Payoff |
|---|---|---|
| ADRs for multi-store decisions (PG vs ES, eventual consistency model, why-Twirp-not-gRPC) | ~half day to write 5–10 retroactive ADRs | Every future LLM query about *why* a path exists has a source to cite |
| Package-level `doc.go` on the ~20–30 major service packages | ~2 hours total | Every embedding-based query retrieves architectural context for free |
| Hide the ES client behind a port (`AudienceSearchIndex` interface) | ~1 day | Architecture self-documenting; one place to add dd-trace + retry + metrics |
| Audit "stringly-typed" boundaries — `map[string]any` and `interface{}` crossing layers | ongoing | Each fix turns a hole in the static graph into a queryable edge |

### Recommended order of operations

**Don't refactor for legibility yet.** First get the SCIP/enrichment system working on the code as it is. Then *use it* — run real queries, see where they fail or return noise. Each failure is a signal about where legibility is lacking. Invest there rather than top-down. The system will tell you where the ROI is.
