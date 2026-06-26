# Jira Proof of Concept — Findings

**Status:** ✅ Successful (2026-05-23)
**Scope:** validate that a small Go program can query Jira Cloud (`beraai.atlassian.net`), list issues/bugs/tickets relevant to a given service, and return data in a shape useful for downstream code-intelligence joins.
**Companion docs:** [scip-poc.md](./scip-poc.md), [blame-poc.md](./blame-poc.md) — the two earlier POCs this rounds out. Together they cover *structural* (SCIP), *temporal/ownership* (blame), and *intent/process* (Jira) data sources over the same codebase.

---

## Executive summary

- `cmd/jira-probe` in vortex authenticates with Atlassian Cloud REST v3 over Basic Auth and exposes three subcommands: `search` (JQL passthrough), `issue <KEY>` (single ticket detail with comments), `recent` (last N days of activity in a project).
- Headline query — *"tickets for building the metrics service"* — answered by `project = SWO AND text ~ "metrics"` returns **15 relevant tickets** in under a second. Mostly bugs in the data-export / metrics-pipeline area, with named owners (Richard, Peter, Frank, Jamal, Peter Miller).
- Spec §11 (Jira enrichment) was written against the deprecated `GET /rest/api/3/search` endpoint. The POC uses `POST /rest/api/3/search/jql` instead — the new endpoint Atlassian moved to in 2024. **Spec correction needed.**
- Discovered a non-obvious gotcha: `/search/jql` returns **HTTP 200 with `{"issues": []}` on failed auth** instead of 401. Silent. The fix is to do an auth-probe against `/myself` first (which correctly returns 401) before trusting an empty search.
- Description and comment bodies are Atlassian Document Format (ADF), a nested JSON tree — not plain text. Probe flattens it inline (~25 lines of code). Anything downstream that wants prose has to do the same.

---

## The four-step validation

### Step 1 — Build the probe

```bash
cd /Users/jamalcole/projects/vortex
go build ./cmd/jira-probe
```

No new module dependencies. Pure stdlib (`net/http`, `encoding/json`, `flag`). Reads `.env` from CWD for `JIRA_API_KEY` (and optionally `JIRA_URL` / `JIRA_USER`). 440 lines total — bigger than the other probes because of the ADF flattener and the issue-detail formatter.

### Step 2 — Auth setup

Atlassian Cloud REST authenticates via Basic Auth where the password is an API token, not a real password. Create one at:

```
https://id.atlassian.com/manage-profile/security/api-tokens
```

…while signed in as the account whose access you want. Drop the token into `vortex/.env`:

```
JIRA_API_KEY=<token>
```

Default `JIRA_URL` is `https://beraai.atlassian.net`. Default email (for `--user`) is unset; pass `--user jcole@bera.ai` (or set `JIRA_USER` in `.env`).

**Critical gotcha — verify with `/myself`, not search.** During POC development the initial token had been issued under a different account; `/rest/api/3/search/jql` returned `HTTP 200 {"issues":[]}` and we mistook it for an empty result. Only `GET /rest/api/3/myself` exposed the underlying `401 AUTHENTICATED_FAILED`. The probe could add an implicit auth-probe on first call to fail loudly; for now, the doc flags it.

### Step 3 — Headline query

```bash
go run ./cmd/jira-probe search --user jcole@bera.ai --limit 15 \
  'project = SWO AND text ~ "metrics" ORDER BY updated DESC'
```

Output:

```
=== JQL: project = SWO AND text ~ "metrics" ORDER BY updated DESC ===
  15 issues (showing up to 15)

  KEY         TYPE          STATUS          ASSIGNEE                UPDATED         SUMMARY
  SWO-3776    Bug           Done            Peter Schreyer          2026-05-18 16:51  [Launchpad] Standardize dialog and overlay styling
  SWO-3792    Bug           Done            Richard Morales-Thomp…  2026-05-18 08:20  Data export failing with Abort Write CSV Row Metrics! Cannot find audience....
  SWO-3786    Bug           Done            —                       2026-05-15 14:24  [LoadMetricsRatings] failed to unmarshall elastic response
  SWO-3788    Bug           Done            —                       2026-05-15 14:24  Graph query GetContribution returns Respondent Request Failed
  SWO-3790    Bug           Backlog         Richard Morales-Thomp…  2026-05-15 13:03  Local filter service loses filter options during create
  SWO-3767    Bug           Done            Peter Schreyer          2026-05-13 19:33  [Dev] Save Filters in Filters Drawer is Throwing an Error
  SWO-3549    Bug           Done            Frank Bardon            2026-05-12 13:51  GAP SMA Feature Fixes
  SWO-3735    Bug           Backlog         —                       2026-05-06 10:05  [Investigate] Download CSV in Time Series - wrong data
  SWO-3734    Bug           Backlog         —                       2026-05-06 10:04  Positioning Brief: Metric Translation Issue
  SWO-3545    Bug           Backlog         Jamal Cole              2026-05-06 09:41  [Rocket] Audiences: Enhance Audience Compilation Verification
  SWO-3701    Sub-task      Done            Peter Schreyer          2026-04-29 17:28  Fix schema, query, and mutation bugs for Preferences
  SWO-3702    Sub-task      Done            Peter Schreyer          2026-04-29 16:15  Fix schema, query, and mutation bugs for Metrics
  SWO-3697    Bug           In Progress     Peter Miller            2026-04-29 12:37  [Graph] Graph Phase 2: Schema, query, mutation fixes
  SWO-3076    Bug           Done            Jamal Cole              2026-04-17 11:38  Allow Respondent Downloader to Download Unawares
  SWO-3690    Bug           Backlog         —                       2026-04-15 18:35  EnterpriseRequestDataExport error with ethnicity group by and B2B sub
```

Useful by inspection alone:
- Predominantly bugs, not features → "building the metrics service" is in a stability-of-existing-code phase, not green-field.
- Three contributors cover most of the ownership (Peter Schreyer, Richard Morales-Thompson, Jamal Cole) — matches the blame-POC headline that the same humans own the audiences/repository code.
- Two `Sub-task`s (SWO-3701, SWO-3702) descend from the same parent — graph-layer schema/query fixes. Likely the metrics-service-build epic itself.

### Step 4 — Drill into a ticket

```bash
go run ./cmd/jira-probe issue --user jcole@bera.ai SWO-3792
```

Output (excerpted):

```
=== SWO-3792 ===
  Data export failing with Abort Write CSV Row Metrics! Cannot find audience....

  type:      Bug
  status:    Done
  priority:  Medium
  assignee:  Richard Morales-Thompson
  reporter:  Peter Miller
  created:   2026-05-15 19:43
  updated:   2026-05-18 08:20

  --- description ---
  Data exports are failing in dev and prod with:
  {
      "status": "DATA_EXPORT_STATUS_ERROR",
      ...
      "errorMessage": "[writeCsvRowsMetrics] Abort Write CSV Row Metrics! Cannot find audience....",
  ...

  --- last 2 comment(s) ---
  Kyle McCloskey · 2026-05-15 19:44
    This has now been assigned to  for Testing.
  Richard Morales-Thompson · 2026-05-15 20:22
    Issue caused by CSV Writers not being able to determine if Total Pop Audience is valid or not. Fixed by adding a method on an Audience type caled IsTotalPop()
```

The resolution comment names a concrete code symbol (`IsTotalPop()`). That symbol is in the SCIP index — meaning we already have the data shape needed to navigate from this ticket to the lines of code that resolved it. (See *How Jira complements SCIP and blame* below.)

### Step 5 — Activity feed

```bash
go run ./cmd/jira-probe recent --user jcole@bera.ai --days 7 --limit 10
```

Returns the last week of SWO activity sorted by `updated`. Useful for *"what's been going on?"* without scraping standups. Output shape identical to `search`.

---

## What `jira-probe` does today

### Subcommands

| Command | Purpose | API call |
|---|---|---|
| `search <JQL>` | List issues matching arbitrary JQL | `POST /rest/api/3/search/jql` |
| `issue <KEY>` | Show one issue: fields, description, labels, components, last N comments | `GET /rest/api/3/issue/{key}` |
| `recent [--project KEY] [--days N]` | Last N days of activity in a project | `POST /rest/api/3/search/jql` (canned JQL) |

### Shared flags

- `--url URL` — Jira base URL (default `https://beraai.atlassian.net`).
- `--user EMAIL` — Atlassian account email.
- `--token TOKEN` — API token (defaults to `$JIRA_API_KEY` from env or `.env`).
- `--limit N` — max results for list-returning commands (default 25).

### Atlassian Document Format (ADF) flattening

Atlassian's v3 API returns description and comment bodies as a nested JSON tree:

```json
{
  "type": "doc",
  "content": [
    {"type": "paragraph", "content": [{"type": "text", "text": "Hello"}]},
    {"type": "codeBlock", "content": [{"type": "text", "text": "main()"}]}
  ]
}
```

…not as plain text. The probe walks this tree, concatenates `text` fields, and emits newlines at block boundaries (`paragraph`, `heading`, `bulletList`, `codeBlock`, `hardBreak`). Mention nodes, embedded media, tables, and code-block syntax markers are silently dropped — fine for a probe, lossy if you wanted faithful rendering. Implementation: ~25 lines, `walkADF()` in `main.go`.

### Performance characteristics

Latency is network-bound:

| Operation | Wall time | Notes |
|---|---|---|
| `search` (15 results) | ~600 ms | Single HTTP round-trip + JSON decode. |
| `issue <KEY>` | ~400 ms | Single GET. Fetches description + comments inline (no extra calls). |
| `recent --days 7` | ~600 ms | Same shape as search. |

Atlassian's free-tier rate limits are loose enough that interactive use is comfortable. The spec's §11 enrichment job (4-hour ticker, paginated full-project sync) is the next thing to test at scale.

---

## Spec corrections — apply to `docs/scip-ai-architecture-spec.md`

These were validated against `beraai.atlassian.net` on 2026-05-23. The spec was written before Atlassian deprecated the GET `/search` endpoint.

### §11 — search endpoint

**Lines ~1455–1460 (paginated search request):** the GET `/rest/api/3/search` endpoint with `startAt`-based pagination was deprecated in 2024 in favor of POST `/rest/api/3/search/jql` with token-based pagination (`nextPageToken`).

```diff
-r, err := client.get("/rest/api/3/search", url.Values{
-    "jql":        {jql},
-    "startAt":    {fmt.Sprintf("%d", startAt)},
-    "maxResults": {"100"},
-    "fields":     {"summary,issuetype,status,priority,assignee,created,updated,description,customfield_10014"},
-})
+r, err := client.postJSON("/rest/api/3/search/jql", map[string]any{
+    "jql":           jql,
+    "nextPageToken": nextPageToken, // "" on first call
+    "maxResults":    100,
+    "fields":        []string{"summary","issuetype","status","priority","assignee","created","updated","description","customfield_10014"},
+})
```

Pagination loop becomes:

```go
for {
    // ... POST as above
    // ... process r["issues"]
    tok, _ := r["nextPageToken"].(string)
    if tok == "" { break }
    nextPageToken = tok
}
```

Note: the response no longer includes `total`. You only know you're on the last page when `nextPageToken` is absent or `isLast: true` is set.

### §11 — auth verification (new addition)

Add a callout to §11 that **`/search/jql` returns HTTP 200 with empty issues on failed auth** — not 401. The enrichment job should probe `/rest/api/3/myself` on startup and abort with a loud error if it returns non-200. Otherwise a rotated/revoked token will silently produce a stale Jira table.

### §11 — ADF flattening (existing code is wrong)

The spec's existing line:

```go
truncate(strField(f, "description"), 1000),
```

…assumes `description` is a string. In v3 it's an ADF document object. `strField` will return `""`. The enrichment writes blank descriptions to `jira_issues.description` and downstream search misses every hit. Fix: route description through an ADF flattener identical to `adfToText()` in `cmd/jira-probe/main.go`.

---

## How Jira complements SCIP and blame

The three indexes — SCIP (structural), blame (ownership/temporal), Jira (intent/process) — answer disjoint questions over the same codebase, all keyed by something cross-joinable:

| Index | Primary key | Carries |
|---|---|---|
| SCIP | `(file, line, col)` → symbol | Calls, implements, definitions |
| blame | `(file, line)` → `(author, sha, time)` | Who, when |
| Jira | `KEY` → `(summary, status, owner, comments)` | Why, status, discussion |

The connecting link between blame and Jira is **commit messages**. Rocket's commits already reference Jira keys: `fix(audiences): [swo-3777] add global audience validation…`. The blame POC surfaces those SHAs; one regex per commit message extracts the ticket key (`SWO-\d+`); a join against the Jira table gives you the *why* behind each blame line.

Concretely, after wiring all three:

> **Q:** *"Who owns the callers of `IAudiencesRepository.Search`, and what tickets caused those lines to be written?"*
>
> 1. SCIP `callers` → 4 file:line refs.
> 2. blame on each → 4 commit SHAs + authors.
> 3. extract `SWO-\d+` from each commit message → up to 4 ticket keys.
> 4. `jira-probe issue KEY` for each → titles, status, comments.

Today this is a manual three-step. With all three probes wrapped in one MCP server it's one tool call. The data is already shaped to support it — see also [scip-design-notes.md](./scip-design-notes.md).

SWO-3792 in §Step 4 is a worked example: a Jira comment names `IsTotalPop()` — a symbol SCIP indexes — and the commit that fixed it is in blame's reach. The triangulation is concrete, not theoretical.

---

## Limitations & known issues

Same spirit as the SCIP and blame POC limitations.

1. **Silent 401 on `/search/jql`.** Documented above. Future probes (and the §11 enrichment) must explicitly check `/myself` to detect auth failure. Otherwise a rotated token produces a Jira table full of nothing and no one notices.

2. **API tokens are tied to a single account.** Whatever account created the token is the account whose permissions apply. A token created under a service account sees only what the service account sees; a token created under a human's account sees that human's projects. If the project list is empty, suspect the token's owner before suspecting the JQL.

3. **ADF is lossy when flattened.** Mention nodes (`@user`), embedded media (image attachments), tables, panel callouts, and code-block language hints are dropped. Fine for grep-style search and human reading; insufficient for high-fidelity rendering. If we ever want to surface ticket bodies verbatim, switch to ADF→Markdown conversion (a library exists; not used here for POC simplicity).

4. **JQL `text ~ "metrics"` is loose.** It matches any text field including summary, description, and comments — so a ticket can match because a *comment* mentions "metrics" even if the ticket isn't about metrics. Tighter: `summary ~ "metrics" OR labels = metrics`. For POC purposes the looser query was right (we don't yet know what conventions the SWO project uses for tagging).

5. **No mapping from project → service.** "Project SWO" is the whole rocket-team Jira. There's no automated way today to derive *"this ticket is about the metrics service"* short of text search, label conventions, or epic linkage. Same problem the blame POC discussed for component naming. Mitigation: see Recommended next step #1.

6. **Comment ordering and pagination.** The probe takes the *last* N comments from `fields.comment.comments`. Atlassian returns up to 100 inline; if a ticket has more than 100 comments you'd need `/rest/api/3/issue/{key}/comment?startAt=…` to page. None of the tickets I tested came close.

7. **Custom-field IDs are tenant-specific.** Spec §11 hardcodes `customfield_10014` (assumed to be the epic-link field). On `beraai.atlassian.net` the epic-link field ID is whatever Atlassian assigned at tenant creation — could differ. POC didn't exercise this; verify by hitting `/rest/api/3/field` and inspecting names.

8. **No write path.** This is read-only. If we ever want to *create* tickets from the agent (e.g. "open a bug for this stale code"), that's a separate auth-scope conversation (`write:jira-work` OAuth scope) and a separate POC.

---

## Recommended next steps

In order of leverage, not chronology:

1. **Compose with SCIP + blame in-memory NOW.** A small wrapper — `scip-probe callers <symbol>` → blame each file:line → extract `SWO-\d+` from each commit message → `jira-probe issue` each key — proves the cross-index join is useful before we build any persistence. ~80 lines. The doc's §"How Jira complements SCIP and blame" sketches the data flow.

2. **Apply the spec corrections above** to `docs/scip-ai-architecture-spec.md` §11. New endpoint (`/search/jql`), new pagination, ADF flattener, auth-failure callout. Half a day's mechanical work; spares the next implementer.

3. **Wire jira-probe into the eventual MCP server.** Same pattern as the SCIP and blame recommendations. Three MCP tools — `jira_search(jql)`, `jira_issue(key)`, `jira_recent(project, days)` — map directly. Plus one fused tool `code_history(symbol)` that does the cross-index join from recommendation #1.

4. **Adopt a labelling convention for service ↔ ticket mapping.** A `service:metrics` label or component on every metrics-service-related ticket would replace text search with `labels = "service:metrics"` — precise, fast, no false positives. Process change, not code; flag it with the team.

5. **Add an auth-probe to the probe.** First call on cold start should hit `/rest/api/3/myself` and exit with a clear error if it returns non-200. Silent-empty-results is the single most likely cause of confusion for anyone else who tries this code.

6. **Build a write probe when the time comes.** Out of scope here but inevitable — agents that can read Jira and not write back are half a tool. Separate auth scope, separate POC.

---

## Artifacts produced by the POC

| Path | What |
|---|---|
| `vortex/cmd/jira-probe/main.go` | The probe. ~440 lines. Three subcommands. |
| `vortex/.env` | `JIRA_API_KEY=…` (not in git). Newly regenerated under `jcole@bera.ai` on 2026-05-23. |
| `vortex/docs/jira-poc.md` | This document. |

No new dependencies in `go.mod`. Toolchain unchanged.
