# Git-Blame Proof of Concept — Findings

**Status:** ✅ Successful (2026-05-22)
**Scope:** validate that `git blame` aggregated across a directory tree can answer ownership questions (e.g. *"who wrote most of the audiences service?"*) on rocket, fast enough to be interactive.
**Companion docs:** [scip-poc.md](./scip-poc.md) — the structural-analysis POC this complements. [scip-design-notes.md](./scip-design-notes.md) — conceptual material.

---

## Executive summary

- `cmd/blame-probe` in vortex aggregates per-line authorship from `git blame --porcelain` across an entire directory tree, in parallel.
- Headline question — *"who wrote most of `services/audiences/`?"* — answered in **243 ms** across 54 files / 9,136 lines: Richard Morales-Thompson owns **84.9 %** (52 of 54 files touched).
- Scales: the full `services/` tree (798 files, ~180 K lines) blames in **3.1 s** at 8 parallel workers.
- Identity merging (alias file + email-based key) collapses the same human's multiple git identities into one row. Without it, Richard's two emails (work + GitHub-noreply) appear as separate authors and inflate apparent contributor count.
- Three subcommands shipped: `who` (top authors), `file` (per-file breakdown), `recent` (most-recent touches).
- Blame and SCIP answer **different** questions: SCIP says *what code calls what*; blame says *who currently owns each line*. Both keyed by `file:line`, so they compose cleanly — a finding worth pursuing in any v2.

---

## The four-step validation

### Step 1 — Build the probe

```bash
cd /Users/jamalcole/projects/vortex
go build ./cmd/blame-probe
```

No new dependencies. Pure stdlib + shell-out to the `git` CLI. (Considered `go-git` but its blame is much slower than the C implementation; the SCIP POC already established the pattern of shelling out to tooling rather than re-implementing it.)

### Step 2 — Run against `services/audiences`

```bash
go run ./cmd/blame-probe who \
  --repo /Users/jamalcole/projects/rocket \
  --aliases cmd/blame-probe/aliases.sample.txt \
  services/audiences
```

Output:

```
blaming 54 files (workers=8)...

=== who wrote services/audiences ===
  HEAD:        eeaedb50
  scanned:     54 files (0 skipped)
  total lines: 9136
  blame time:  243ms

=== top 10 authors ===
   lines    pct  files  author
    7759  84.9%     52  bera-richard-morales-thompson <rmoralesthompson@bera.ai>
    1112  12.2%     10  Peter Schreyer <pschreyer@bera.ai>
     254   2.8%      7  bera-jamal-cole <jcole@bera.ai>
      11   0.1%      1  Frank Bardon Jr. <72261866+bera-frankbardon@users.noreply.github.com>

=== concentration ===
  top 1 author:  84.9%
  top 3 authors: 99.9%
  total authors: 4
```

Headline answer: **Richard Morales-Thompson wrote ~85 % of the audiences service.** Peter Schreyer owns most of the BQL zip-codes validator. The bus factor on this service is effectively 1.

### Step 3 — Drill in per file

```bash
go run ./cmd/blame-probe file \
  --repo /Users/jamalcole/projects/rocket \
  --aliases cmd/blame-probe/aliases.sample.txt \
  --top 2 \
  services/audiences/internal/bql
```

Output (abridged):

```
=== per-file ownership: services/audiences/internal/bql ===
  HEAD: eeaedb50   files: 17   skipped: 0

services/audiences/internal/bql/custom_operators_test.go  (506 lines)
     506   100%  bera-richard-morales-thompson <rmoralesthompson@bera.ai>
services/audiences/internal/bql/validate_zip_codes_test.go  (426 lines)
     426   100%  Peter Schreyer <pschreyer@bera.ai>
services/audiences/internal/bql/get_audience_zip_codes_test.go  (328 lines)
     313    95%  bera-peter-schreyer <pschreyer@bera.ai>
      15     5%  bera-richard-morales-thompson <rmoralesthompson@bera.ai>
services/audiences/internal/bql/compile.go  (170 lines)
     170   100%  bera-richard-morales-thompson <rmoralesthompson@bera.ai>
...
```

Useful for the more specific question *"if I want to change file X, who do I ask?"* — answered by the top-1 line on each row.

### Step 4 — See what changed recently

```bash
go run ./cmd/blame-probe recent \
  --repo /Users/jamalcole/projects/rocket \
  --top 5 \
  services/audiences
```

Output:

```
=== most-recent touches: services/audiences ===
  HEAD: eeaedb50   files: 54

  sha         when                 author                  file / summary
  3a31a40fce  2026-05-15 19:46  Richard                 services/audiences/handle_get_audiences.go
                                                fix(metrics): [swo-3792] fix issues w/ audience is null
  d3e4a36f3f  2026-05-15 15:58  bera-richard-morales-…  services/audiences/internal/repository/validate.go
                                                fix(audiences graph): [swo-3787] fix error messaging for Audience schema (#992)
  ...
```

This is a `git log -1` per file, sorted, parallelized — useful for *"what's been active here lately?"* without scrolling commit history by hand.

---

## What `blame-probe` does today

### Subcommands

| Command | Purpose | Cost |
|---|---|---|
| `who    <path>` | Top authors by lines owned across all tracked files under `<path>` | One `git blame` per file, parallelized |
| `file   <path>` | Per-file top-N authors, sorted by file size | Same as `who` |
| `recent <path>` | Most-recently committed file in `<path>` first | One `git log -1` per file, parallelized |

### Shared flags

- `--repo PATH` — target git repo (default `.`).
- `--workers N` — parallel git subprocesses (default 8). Diminishing returns past CPU count.
- `--exclude GLOBS` — comma-separated glob patterns to skip. Defaults exclude generated Go (`*.pb.go`, `*.twirp.go`, `*.pb.gw.go`, `*_gen.go`, `*_mock(s).go`), directories named `mocks/`, `gen/`, and lockfile-style files.
- `--aliases PATH` — file of `alias_email=canonical_email` pairs to merge a single human's multiple git identities. Sample at `cmd/blame-probe/aliases.sample.txt`.
- `--top N` — how many rows to display.

### Identity merging

`git blame` attributes each line to the `(author name, author email)` recorded on the commit. The same human can show up under several identities:

1. **Same email, different name** — `Peter Schreyer` vs. `bera-peter-schreyer`, both `pschreyer@bera.ai`. **Auto-merged** by email key.
2. **Different email** — Richard's commits split between `rmoralesthompson@bera.ai` (work) and `77686597+bera-richard-morales-thompson@users.noreply.github.com` (GitHub web edits / squash-merges). **Merged via `--aliases`** file.
3. **Bots & service accounts** — left distinct on purpose; aliases only collapse what you tell them to.

Without aliases the rocket headline reports 5 authors at 84.6 % top-1; with the one-line alias file in this repo it reports 4 authors at 84.9 %. The qualitative answer doesn't change, but the numbers get more honest.

### Performance characteristics

Measured on `/Users/jamalcole/projects/rocket` at HEAD `eeaedb50`:

| Scope | Files | Lines | Wall time | Throughput |
|---|---|---|---|---|
| `services/audiences` | 54 | 9,136 | 243 ms | ~37 K lines/s |
| `services` (whole tree) | 798 | 179,949 | 3.1 s | ~58 K lines/s |
| `services/audiences/internal/bql` | 17 | 3,028 | 220 ms | ~14 K lines/s |

Bottleneck is `git blame` itself, not parsing or aggregation. Workers > 8 give marginal speedup on this hardware.

---

## How blame complements SCIP

Both indexes are keyed by `file:line` and both answer questions about a single codebase, but they're answering **disjoint** questions:

| Question | SCIP | blame |
|---|---|---|
| *Where is `Search` called from?* | ✅ exact, structural | ✗ |
| *What implements `IAudiencesRepository`?* | ✅ via Relationship records | ✗ |
| *Who wrote most of the audiences service?* | ✗ | ✅ |
| *Who last touched `validate.go:65`?* | ✗ | ✅ |
| *Who owns the 4 callers of `IAudiencesRepository.Search`?* | partial | partial |

The last row is the interesting one. SCIP found the 4 callers in `<100 ms` (see [scip-poc.md](./scip-poc.md) step 5). Blame can tell us who owns each of those 4 lines. **A join on `file:line` between the SCIP occurrence table and a per-line author table answers "who would need to review a refactor of this method?"** — a question neither index can answer alone.

This isn't speculation; the data shapes already match. SCIP `Occurrence` records carry `(symbol, range)` where `range` decodes to `file:line:col`. Blame produces `(file, line) → (author, sha, time)`. A `LEFT JOIN` on `(file, line)` is straightforward — in SQL when we eventually have a DB, or in memory now.

This is worth noting in [scip-ai-architecture-spec.md](./scip-ai-architecture-spec.md) as a new enrichment module: §9 covers DB-schema enrichments, but ownership/temporal enrichment from blame isn't yet listed. (See *Recommended next steps* below.)

---

## Limitations & known issues

Same spirit as the SCIP POC's limitations — observed, not blocking, but each one will surface again.

1. **Blame credits the *last* toucher, not the *real* author.** A refactor that re-indents a file rewrites every blame line for that file. The "real" author may be invisible. Mitigation: maintain a `.git-blame-ignore-revs` file in the repo with mechanical-refactor SHAs. The probe respects whatever the repo's git is configured to ignore; rocket doesn't currently have one. Worth proposing.

2. **`git blame` doesn't distinguish lines of code from comments or whitespace.** A file that's 50 % copyright-header is counted the same as one that's 50 % logic. For ownership-of-logic specifically, future improvement: optionally pass each blame hit through a "is this a meaningful line?" filter (non-blank, non-comment).

3. **The same human can appear as multiple identities.** Documented above. The alias file handles the common cases but is a manual artifact. A more durable solution would be reading a `.mailmap` file at the repo root — `git blame --use-mailmap` already implements this. We don't use it today; switching to it would eliminate the need for the alias file when rocket has a `.mailmap`. (Currently rocket does not.)

4. **Merge commits + squash-merges fuzz the credit.** A "squash and merge" PR shows up as a single commit authored by whoever clicked the button, with the body listing the original authors as `Co-authored-by:` trailers. `git blame` ignores trailers — only the commit's `author` field is used. This is why so much rocket code is credited to a GitHub-noreply email: those are PR-merge authors, not the actual contributors. **Partial fix:** the alias file maps the noreply email to a person, which works when the squash-clicker is consistent. **No fix in scope:** when the click-author and the code-author differ, blame attributes to the wrong human.

5. **Renames are followed by default, copies are not.** `git blame` follows file renames automatically (`-M`), but `-C` (detect copy-paste from another file) is off because it's slow. Means: if logic was lifted from another file rather than moved, blame credits the lifter, not the original author. Probably fine for the questions this POC targets; flag if it bites later.

6. **Recent commits dominate "recent" view.** The `recent` subcommand sorts by `git log -1` per file — the *last* commit touching each file. If the same commit touched 30 files, those 30 rows all share the same SHA. Useful, but not the same as "what was the most active subdir last week?" — that would be a different aggregation.

7. **Scaling: 800 files in 3 s is fine; 50,000 wouldn't be.** Each blame spawns a git subprocess. At rocket scale we're well inside acceptable; at monorepo scale this would need to either (a) cache results keyed by `(file, HEAD)`, (b) use libgit2 in-process, or (c) lean on a precomputed index. Out of scope for POC; in scope for any production use.

8. **Binary files / never-blamable files emit errors.** Currently surfaced as a "skipped" list. Defaults are tight enough that none triggered on rocket (54 of 54 succeeded).

---

## Recommended next steps

In order of leverage, not chronology:

1. **Propose a `.mailmap` and `.git-blame-ignore-revs` to the rocket repo.** Both are git-native, both eliminate whole classes of attribution error, and both improve every tool that consumes blame — not just this one. Half a day's work to compile the alias list and identify the mechanical-refactor SHAs. The current `cmd/blame-probe/aliases.sample.txt` is the seed.

2. **Add a blame-as-enrichment module to the SCIP spec.** Spec §9 covers DB-schema enrichments. Author/temporal data joined onto the SCIP occurrence table opens a new class of question — *"who owns the callers of X?"*, *"which interfaces have only stale implementers?"* — that pure SCIP can't answer. Small addition (~200 lines) and matches the existing enrichment pattern.

3. **Wire blame queries into the eventual MCP server.** Same shape as the SCIP POC's recommendation #3. Three tools — `who_wrote(path)`, `file_owners(path)`, `recent_touches(path)` — are direct mappings of the subcommands here. Roughly half a day on top of the SCIP MCP server.

4. **Add a `--mailmap` flag (or always-on) using `git blame --use-mailmap`.** Once rocket has a mailmap, this becomes the default merging strategy and the alias-file flag becomes a fallback. Trivial code change.

5. **Cache by `(repo, HEAD, path)` if any of this gets called interactively.** Blame at rocket scale is fast enough for ad-hoc CLI use; if it gets wired into an MCP server hit by every chat turn, cache the results. Invalidation rule is simple — HEAD changed → invalidate.

6. **Compose with SCIP in-memory now.** A small wrapper that runs `scip-probe callers <symbol>` and feeds each `file:line` into a blame lookup would prove the join is useful before we build any persistence. ~50 lines of Go.

---

## Artifacts produced by the POC

| Path | What |
|---|---|
| `vortex/cmd/blame-probe/main.go` | The probe. ~610 lines. Three subcommands. |
| `vortex/cmd/blame-probe/aliases.sample.txt` | Sample alias file demonstrating the format; collapses Richard's two emails. |
| `vortex/docs/blame-poc.md` | This document. |

No new dependencies in `go.mod`. Toolchain unchanged from the SCIP POC.
