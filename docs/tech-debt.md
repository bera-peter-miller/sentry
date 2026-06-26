# Vortex — tech debt log

Open items deferred until after the lead demo (2026-05-27). Severity / effort estimates are rough.

---

## 1. ⚠️ Credential leak via `flag.PrintDefaults()` in probes — **HIGH**

**Status:** patched in `cmd/datadog-probe/main.go`; **NOT patched** in `cmd/jira-probe/main.go`, `cmd/confluence-probe/main.go`.

**Symptom.** All three probes register shared auth flags with the env-derived value as the *default*:

```go
apiF := fs.String("api-key", os.Getenv("DATADOG_API_KEY"), "DD API key")
```

When `flag.Parse` fails (e.g. unknown flag, `--bogus`, or a query that starts with `-`), it calls `flag.PrintDefaults()`, which prints the *actual default value* — i.e. the live secret read from `.env`. The secret ends up in terminal scrollback, CI logs, and anywhere stderr is captured.

**Fix (already applied to datadog-probe):** declare the flag with an empty default, resolve env fallbacks in the closure that builds `*config`. PrintDefaults then shows only the env var name as the documented source.

```go
// before — leaks
apiF := fs.String("api-key", os.Getenv("DATADOG_API_KEY"), "...")

// after — safe
apiF := fs.String("api-key", "", "DD API key (default $DATADOG_API_KEY)")
// resolve os.Getenv inside the buildCfg() closure
```

**Why deferred:** demo deadline; the live demo doesn't trigger the failure path. Patch immediately after the demo lands.

**Effort:** ~10 min for jira-probe + confluence-probe (mechanical change matching the datadog-probe diff).

**Action items:**
- [ ] Apply the same redaction pattern to `cmd/jira-probe/main.go` (`--user`, `--token`).
- [ ] Apply to `cmd/confluence-probe/main.go` (`--user`, `--token`).
- [ ] Add a smoke test that runs `./<probe> bogus 2>&1 | grep -E '[A-Za-z0-9]{32}'` and fails the build if any 32+ char token-looking string appears.

---

## 2. Rotate the Datadog API + Application keys leaked on 2026-05-27 — **HIGH**

During demo prep, `./datadog-probe services` was run with a query starting with `-` (`-service:rocket-audiences-main …`), which `flag.Parse` rejected as an unknown flag and triggered `PrintDefaults()` — printing both keys to terminal stdout/stderr. Tokens visible in scrollback prefix `6dd995e4…` (API) and `ddapp_nU6CvvK…` (app).

**Action items:**
- [ ] Datadog → Personal Settings → API Keys → revoke the leaked API key, create new
- [ ] Datadog → Personal Settings → Application Keys → revoke the leaked app key, create new
- [ ] Update `.env` with the new values
- [ ] Confirm `./datadog-probe whoami` reports `valid for site datadoghq.com` with the new pair

---

## 3. Probe flag-order UX footgun — **MEDIUM**

All five probes use Go's stdlib `flag`, which **stops parsing at the first positional argument.** This means:

```bash
# silently broken — --limit 5 is appended to the JQL string
./jira-probe search 'project = SWO' --limit 5

# correct
./jira-probe search --limit 5 'project = SWO'
```

When the flag is required for auth (e.g. `--user`), the failure mode is "missing required config" — at least loud. When it's a tuning flag (`--limit`, `--comments`, `--top`, `--group-by`), it's silently dropped and the server either ignores it (Jira/Confluence) or rejects the now-malformed positional (Datadog: `Cannot parse query`).

Tripped over this 3× during demo prep. Every probe has the same wart.

**Fix:** swap `flag` for `pflag` (Cobra-compatible, supports interleaved positionals and `--`-terminated arg lists out of the box). Mechanical refactor.

**Effort:** ~30 min total across all five probes. New go.mod dependency (`github.com/spf13/pflag`).

**Why deferred:** the demo script puts flags in the correct order. Real fix is one PR after the demo.

---

## 4. Datadog probe is missing `count` and `topcallers` subcommands — **LOW**

`cmd/datadog-probe` currently exposes only `services` (group-by aggregate) and `whoami`. Two operations from the demo handout still require raw `curl`:

- **Ungrouped totals** (handout §6f, the GetBrands fan-out ratio) — needs a `count` subcommand: same aggregate body minus the `group_by` field.
- **Parent-service rollups** (`@_dd.parent_service`) — the facet returned 0 buckets during testing, suggesting it's not populated/indexed in this DD config. Need to investigate before promising a `topcallers` subcommand.

**Effort:** `count` is ~20 LOC. `topcallers` is gated on resolving the facet question (~1 hour investigation).

---

## 5. Probes don't share a common base — **LOW**

`.env` loading, env-var fallback, `--site`/`--url`/`--user`/`--token` shared-flag wiring, the basic-auth HTTP client wrapper — all five probes have near-identical 30-line implementations of these. Plus the credential-leak bug (#1) only got fixed in one probe because there's no shared code.

**Fix:** extract `internal/probebase` package with `LoadDotEnv()`, `EnvOr()`, and a `BasicAuthClient` struct. Each probe imports it.

**Effort:** ~1 hour. Best done *after* #1 and #3 since those rewrites are the natural moment to deduplicate.

---

## 6. `feature/datadog-augmentation` branch unmerged in rocket repo — **MEDIUM**

Datadog spans for the rocket service are currently missing the per-request augmentation (route tags, caller identity, payload-shape attributes) needed to see meaningful detail in request traces. The work exists on `feature/datadog-augmentation` in the rocket repository but has not been merged to main.

**Impact on Vortex.** Without that branch in production:
- `./datadog-probe services` returns aggregate hit counts but spans lack the custom tags that would make `group_by` slices (per-route, per-caller, per-tenant) useful.
- The GetBrands fan-out demo works because raw span counts are enough, but any "show me slow requests for tenant X on route Y" question against rocket will return thin/unhelpful results until the branch ships.

**Action items:**
- [ ] Get `feature/datadog-augmentation` reviewed and merged in the rocket repo.
- [ ] Confirm new tags appear on spans for `service:rocket-audiences-main` (and siblings) post-deploy.
- [ ] Revisit any Vortex demo queries that currently fall back to coarse aggregates.

**Why deferred:** ownership sits in the rocket repo, not Vortex. Track here so the dependency isn't forgotten.

---

## 7. MCP server doesn't exist yet

The demo lands on "wrap all five probes as MCP tools" as the next milestone, but no `cmd/mcp-server` directory exists. Tracked separately from tech debt — this is the next *feature*, not debt. Listed here for visibility only.

**Where it should land:** `cmd/mcp-server/main.go` using the official Go MCP SDK over Streamable HTTP. Each existing probe subcommand becomes a tool: `find_callers`, `blame_who`, `jira_search`, `confluence_search`, `dd_services`.

---

## Closed

_(none yet)_
