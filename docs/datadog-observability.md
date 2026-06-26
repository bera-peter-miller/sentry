# Datadog observability — tech debt notes + tracer tagging plan

Three independent pieces of work around Twirp service observability:

1. A specific fan-out tech debt finding in `GetBrands` — used here as a motivating example that the current Datadog tags can't fully explain.
2. A generic plan to tag Datadog spans with decoded Twirp request fields, which unblocks §1 and applies to every Twirp method in the codebase.
3. Environment distinguishability across rocket services (env tag, service-name suffix, git branch/SHA).

Data windows differ per section — §1 references 2026-04-20 → 2026-05-20 (queried 2026-05-20); §3 uses a rolling 7-day window.

## Status

| Piece | Code | Deployment |
|---|---|---|
| §2 interceptor + hooks change | Drafted on `feature/datadog-augmentation`: `utils/twirp/tracing_interceptor.go`, `utils/twirp/tracing_interceptor_test.go`, `utils/twirp/hooks.go`, `utils/twirp/hooks_test.go`. Includes the env-driven `TaggingConfig` + `protoTaggingConfigFromEnv()` described in *Per-environment enable/disable* below. | **Not yet activated.** Every service still falls into the env-name default (off in prod, on elsewhere) because no `cmd/*/main.go` overrides it explicitly. Once `feature/datadog-augmentation` merges and a service redeploys, beta/dev instances will start emitting `rpc.req.*` tags automatically; prod stays opaque until `DD_TRACE_PROTOFIELD_TAGGING=on` is set on that deploy. |
| §3 plan (a) release_helper flags | Drafted in the same branch: `experiments/release_helper/main.go` (+22) | **Not yet wired into CI.** Build pipeline does not pass `-branch`/`-sha` yet — tags simply absent until it does. |
| §3 recommendations 2–4 (authz consolidation, suffix convention, launchpad typo) | Not started | Pending owners. |

---

## 1. Tech debt: GetBrands fan-out

Source function: `func (s *Service) GetBrands(ctx context.Context, req *brandscape.GetBrandsRequest) (*brandscape.GetBrandsResponse, error)` at `rocket/services/brandscape/brandscape_brands.go:30`. Picked as the first concrete example because the fan-out it exposes is hard to diagnose with today's tags — which motivates §2.

### Observation

| Signal | Count (30d) | Notes |
|---|---|---|
| `service:rocket-brandscape-main operation_name:twirp.handler @http.url:/.../GetBrands` | **10,366** | Authoritative server-side handler count |
| `service:graphql resource_name:BrandscapeQuery.brands` | **1,430** | Upstream GraphQL field that fronts the call |
| Fan-out ratio | **~7.25×** | Twirp calls per GraphQL field call |

A single hit on the GraphQL field `brandscape.brands(ids: $ids)` triggers ~7 backend Twirp `GetBrands` calls on average. The top GraphQL operations that drive `brandscape.brands` traffic — `SearchBrandscape`, `GetTimeSeriesMetrics`, `GetBrandsets`, `GetOverviewTimeSeriesMetrics` — don't all call `brands(ids: $ids)` directly, which means at least some of the fan-out comes from internal resolver chaining or non-GraphQL clients hitting Twirp directly.

### Why it's debt

- **Capacity sizing distortion.** Internal capacity planning that assumes "one GraphQL request ≈ one backend call" is off by ~7×.
- **Latency tax.** Even at low per-call latency, 7× serial calls compound. If the fan-out is sequential (N+1 in a resolver loop), p95 suffers; if it's parallel, it amplifies upstream load spikes.
- **Caching is invisible.** We can't tell from APM alone whether the gateway is caching (the cache-hit path wouldn't produce a Twirp span). If it isn't, batch resolution (single `GetBrands(ids: [all])` instead of N×`GetBrands(ids: [one])`) is on the table.
- **Direct-to-Twirp callers are unaccounted for.** The 8,936 unexplained calls (10,366 − 1,430) may be from a different gateway (`bera/graph-server`), an internal job, or a misconfigured client.

### Recommended follow-up

1. Pick one trace_id with `BrandscapeQuery.brands` and count its child `GetBrands` Twirp spans — confirms or rules out N+1 inside the resolver.
2. Group Twirp `GetBrands` spans by **caller service** (use the `@_dd.parent_service` tag if present, or join via `parent_id`) — surfaces the non-GraphQL callers.
3. If N+1 is confirmed: batch in the resolver. If a non-GraphQL caller is found: name an owner and assess whether the call pattern is correct.

### Where this is blocked

Until we have **request-field tags on the Twirp span** (see §2 below), we can't tell *which* `ids` shapes drive the fan-out: e.g., 7 calls of `ids=[single]` vs 1 call of `ids=[seven]`. The fix in §2 unblocks this analysis.

---

## 2. Plan: serialize Twirp request fields into span tags

This is the generic interceptor — it applies to every Twirp method, not just `GetBrands`. `GetBrandsRequest` shows up below as a worked example because §1 above is the immediate driver, but the same machinery tags `SearchRequest`, `GetTimeSeriesMetricsRequest`, etc. without per-method code.

### Current state

`GetBrandsRequest` (rocket/rpc/brandscape/v2/brandscape.proto:213):

```proto
message GetBrandsRequest {
  repeated string ids = 1;
  optional int32 dataset_id = 2;
}
```

The dd-trace-go Twirp integration (`ddtwirp.WrapServer` at `cmd/brandscape/main.go:58`) creates the `twirp.handler` span and populates `@http.url`, `@http.method`, `@rpc.system` — but never inspects the decoded request body.

Twirp `ServerHooks` (the existing extension point in `utils/twirp/request_log_hooks.go`) only receive `ctx` and cannot see the typed request object — they're unsuitable for field-level tagging.

The right extension point is a **Twirp interceptor**. Generated Twirp servers already chain interceptors at `serverOpts.Interceptors` (visible in every `*.twirp.go` — e.g. `rpc/audiences/v2/audiences.twirp.go:1312`). The user-facing option is `twirp.WithServerInterceptors(...)`. No interceptors are currently registered anywhere in the codebase — this would be the first.

### Design

Add a single generic interceptor that runs in front of every Twirp method, reflects over the decoded protobuf request, and writes a curated set of tags onto the active Datadog span.

```go
// utils/twirp/tracing_interceptor.go (new file)

type TaggingConfig struct {
    // Enabled gates the reflective field-walk and tag emission. When false,
    // the interceptor is a no-op pass-through (one map lookup + one return).
    // Use this to opt prod out while keeping dev/beta instrumented.
    Enabled bool

    // Optional per-service overrides (defaults applied if zero-valued).
    MaxStr        int // singular string length before truncation; default 200
    MaxListInline int // list/map count threshold for inline vs sample; default 10
    SampleN       int // count of values in a sample tag; default 5
    MaxDepth      int // nested message recursion cap; default 3

    // EnableShapeRedaction toggles Layer 3 regex sniffing (off by default).
    EnableShapeRedaction bool
}

// ProtobufFieldTagInterceptor walks the decoded request via protoreflect
// and tags the active span with rpc.req.<field>=<value> for safe fields.
// High-cardinality fields are summarized (count/size) rather than tagged
// with raw values to keep facet cardinality manageable in Datadog.
//
// If cfg.Enabled is false the interceptor short-circuits before any
// reflection — zero observable cost beyond the function-call indirection
// Twirp already pays for every registered interceptor.
func ProtobufFieldTagInterceptor(cfg TaggingConfig) twirp.Interceptor {
    return func(next twirp.Method) twirp.Method {
        return func(ctx context.Context, req interface{}) (interface{}, error) {
            if !cfg.Enabled {
                return next(ctx, req)
            }
            if span, ok := tracer.SpanFromContext(ctx); ok && req != nil {
                if m, ok := req.(proto.Message); ok {
                    tagProtoFields(span, "rpc.req", m.ProtoReflect(), cfg, 0)
                }
            }
            return next(ctx, req)
        }
    }
}
```

### Per-environment enable/disable

`cfg.Enabled` is the kill-switch. The intent is to default it off in `env:prod` until we've validated performance under real load, while leaving it on everywhere else so we still get the diagnostic value the rest of this plan describes.

Driven from the deploy environment, not a hardcoded list, so it tracks env naming changes (see §3):

```go
// utils/twirp/hooks.go (extending BuildHookStack)

func protoTaggingConfigFromEnv() TaggingConfig {
    // DD_TRACE_PROTOFIELD_TAGGING: "on" | "off" | "" (use env default).
    switch strings.ToLower(os.Getenv("DD_TRACE_PROTOFIELD_TAGGING")) {
    case "on":
        return TaggingConfig{Enabled: true}
    case "off":
        return TaggingConfig{Enabled: false}
    }
    // Default policy: on everywhere except prod. Flip prod on later via env
    // var once §2 rollout step 3 has shown the perf delta is negligible.
    return TaggingConfig{Enabled: os.Getenv("DD_ENV") != "prod"}
}
```

Two-axis control by design:

- **Env-var override (`DD_TRACE_PROTOFIELD_TAGGING=on|off`)** wins. Useful for forcing a single prod instance on for a debugging session, or forcing a dev instance off if it's hot.
- **Env-name default** (off in prod, on elsewhere) means new services inherit the safe default without ceremony.

A service that wants the interceptor permanently disabled — e.g. one whose hot path is already tag-saturated — can wire `BuildHookStack` to pass `TaggingConfig{Enabled: false}` directly and ignore the env var. The config is plumbed through `HookBuilderConfig` (the same struct Layer 3 lands in), so this is a single-field change at the service's `cmd/<svc>/main.go`.

Important: `Enabled: false` makes the interceptor a no-op walker; **it does not stop Twirp from deserializing the request body.** Twirp's generated handler decodes the protobuf before any interceptor runs — that cost is paid regardless and is unaffected by this config. What the flag avoids is the additional `protoreflect.Range`, per-field type switch, tag-string formatting, and span `SetTag` calls. That's the part with a non-zero (if small) CPU cost we're conservatively keeping out of prod until measured.

### Field-tagging rules

Walked via `protoreflect.Message.Range`. Constants tuned for legibility, not theoretical optimum:

- `MAX_STR = 200` (singular string length before truncation)
- `MAX_LIST_INLINE = 10` (list/map count below which we inline all values; above, we sample)
- `SAMPLE_N = 5` (how many values to include in a sample tag)
- `MAX_DEPTH = 3` (nested message recursion cap)

For each populated field:

| Field shape | Action | Example tags |
|---|---|---|
| Singular scalar (int*, float*, bool, enum) | tag value | `rpc.req.dataset_id = 42` |
| Singular string, length ≤ MAX_STR | tag value | `rpc.req.mode = "category"` |
| Singular string, length > MAX_STR | tag length + truncated value | `rpc.req.term.len = 312`, `rpc.req.term = "lorem ipsum…"` |
| **Repeated (list), len ≤ MAX_LIST_INLINE** | tag count + each value (subject to per-value scalar rules) | `rpc.req.ids.count = 3`, `rpc.req.ids = "[a,b,c]"` |
| **Repeated (list), len > MAX_LIST_INLINE** | tag count + sample of first SAMPLE_N values | `rpc.req.ids.count = 300`, `rpc.req.ids.sample = "id1,id2,id3,id4,id5"` |
| **Map, size ≤ MAX_LIST_INLINE** | tag size + each k:v as `rpc.req.<field>.<key> = <value>` (sorted keys for determinism) | `rpc.req.flags.size = 2`, `rpc.req.flags.beta = true`, `rpc.req.flags.dryrun = false` |
| **Map, size > MAX_LIST_INLINE** | tag size + sample of first SAMPLE_N k:v pairs (sorted keys) | `rpc.req.attrs.size = 40`, `rpc.req.attrs.sample = "k1=v1,k2=v2,k3=v3,k4=v4,k5=v5"` |
| Bytes | tag size only — never the value | `rpc.req.payload.size = 1024` |
| Nested message | recurse, depth-capped at MAX_DEPTH | `rpc.req.pagination.limit = 20` |
| Field marked sensitive (see §Sensitive data policy below) | omit value; emit presence marker only | `rpc.req.user_email.present = true` |

**The cardinality safeguard.** `GetBrandsRequest.ids` can carry hundreds of distinct brand IDs per call. Two protections:

1. The `count` tag is always low-cardinality (small integer space).
2. The `sample` tag is a single comma-joined string — its uniqueness is bounded by **the number of distinct requests**, not by the product of value spaces. Even with 1M unique IDs in the system, the sample tag has at most one new value per call.

**Sample tags should be configured non-faceted in Datadog.** Faceted tags get indexed for dropdown enumeration and are subject to per-facet-key cardinality limits (~10k unique values/day on most plans). Sample tags would burn through that. Keep them searchable (`@rpc.req.ids.sample:id123` still works to find specific calls) but not faceted. Apply this as a one-time admin config in Datadog APM > Facets after the first deploy.

### What GetBrands spans look like after the change

`GetBrands(ids=[a,b,c], dataset_id=42)` — small list, inlined:

```
rpc.req.ids.count = 3
rpc.req.ids = "[a,b,c]"
rpc.req.dataset_id = 42
```

`GetBrands(ids=[300 strings], dataset_id=42)` — large list, sampled:

```
rpc.req.ids.count = 300
rpc.req.ids.sample = "BRD_001,BRD_002,BRD_003,BRD_004,BRD_005"
rpc.req.dataset_id = 42
```

For comparison, a typical search call `SearchRequest(term="foo", dataset_id=42, limit=20, offset=0, subscription=99)`:

```
rpc.req.term = "foo"
rpc.req.dataset_id = 42
rpc.req.limit = 20
rpc.req.offset = 0
rpc.req.subscription = 99
```

### Sensitive data policy

Goal: keep tags useful by *not* blanket-redacting, but never let PII or credentials reach Datadog. Layered defense — each layer catches what the previous missed.

#### Layer 1: schema annotation (explicit, authoritative)

Reuse the existing `(tagger.tags)` extension at `rocket/rpc/tagger/tagger.proto:10` with a new `trace:` namespace. Three modes:

```proto
message ExampleRequest {
  string user_email   = 1 [(tagger.tags) = "trace:skip"];          // never tag
  string display_name = 2 [(tagger.tags) = "trace:hash"];          // tag a stable hash, not the value
  string region       = 3 [(tagger.tags) = "trace:allow"];         // explicit allow, bypasses Layer 2 heuristics
  string ids          = 4;                                         // default: subject to rules above
}
```

- `trace:skip` — value never emitted; only a presence marker (`<field>.present = true`) goes on the span.
- `trace:hash` — emit `<field>.hash = <first-8-hex-of-sha256>`. Lets us correlate "same user across spans" without storing the identifier. Bounded cardinality per real-world user count.
- `trace:allow` — bypasses Layer 2's name-based heuristic for the (rare) cases where a heuristically-suspicious field name is actually benign (`token_type` enum, `email_template_id`, etc.).

This composes with the existing `db:"..."` annotation by space-separating keys: `[(tagger.tags) = "db:\"my_col\" trace:skip"]`. Parser splits on whitespace, then on first colon per token.

#### Layer 2: field-name heuristic (default-safe for new code)

Before tagging any field, the interceptor checks the field name (case-insensitive) against a denylist of suffixes/substrings:

```
email, e_mail, mail
password, passwd, pwd
token, secret, api_key, apikey, access_key, private_key
auth, authorization, bearer, jwt, session
ssn, social_security
credit_card, cc_number, card_number, cvv, cvc
phone, mobile, telephone
```

Match → treat as `trace:skip` unless the schema explicitly says `trace:allow`. This is conservative-by-default: a new proto field named `customer_email` is auto-skipped without anyone remembering to annotate it.

Maintained in `utils/twirp/tracing_interceptor.go` as a sorted slice; review on each new entry. Keep it short — false-positives have an escape hatch (`trace:allow`).

#### Layer 3: value-shape detection (defense in depth, opt-in)

For singular string fields that pass Layers 1 & 2, optionally run a regex sniff against well-known sensitive patterns:

- JWT shape: `^ey[A-Za-z0-9_-]+\.ey[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`
- Bearer-ish: starts with `Bearer ` (case-insensitive)
- Email shape: standard simplified email regex
- API-key shape: long high-entropy strings (heuristic; e.g. ≥32 chars with high alphabet diversity)

On hit, replace value with `<redacted-by-shape:jwt>`. This costs a regex match per tagged string — only enable on services where Layer 1+2 audits are incomplete. Off by default; flagged in `HookBuilderConfig`.

#### Layer 4: PII audit checklist (process)

Before this interceptor lights up on a new service:

1. `grep -RnE "(email|token|secret|password|key|auth|ssn|phone|card)" rpc/**/*.proto` — sanity check that the heuristic would catch existing sensitive fields. Annotate any miss with `trace:skip`.
2. For any string field annotated `trace:allow`, document *why* in a one-line proto comment.
3. New proto messages added after rollout get a checkbox in PR template: "I have reviewed string fields for PII and annotated as needed."

#### Layer 5: access control (out of scope here, but worth noting)

Even non-PII fields can be commercially sensitive — counts of customers, revenue figures, internal dataset IDs. Datadog APM access is broad; assume any tagged value is visible to anyone with the org's Datadog login. Two practical consequences:

- Do **not** tag absolute monetary values or churn-risk-style signals on spans. Use the `db:` channel for those if they need to flow somewhere persistent.
- For high-sensitivity services (payments, auth), prefer `trace:hash` over raw values across the board.

#### What "obfuscate" means in this plan

- `trace:skip` → field absent from tag value; presence-only marker.
- `trace:hash` → stable per-value SHA256 prefix; correlation works, raw value never leaves the box.
- Layer 3 redaction → field name kept, value replaced with `<redacted-by-shape:<kind>>`.

None of these strip the field entirely from the proto-walk — we always emit *something* that confirms the field was populated, so a span with `rpc.req.user_email.present = true` is still observably different from a span where that field was unset. That's the "don't obfuscate by erasing" principle: the *shape* of the request stays visible even when contents don't.

### Files added

Drafted on `feature/datadog-augmentation`:

| File | State | Notes |
|---|---|---|
| `utils/twirp/tracing_interceptor.go` | **new** (~400 lines) | Interceptor + `walk` over `protoreflect.Message` + tagger-option parsing (`parseTraceTag`) + name heuristic + shape detection. |
| `utils/twirp/tracing_interceptor_test.go` | **new** (~320 lines) | Table-driven tests covering the rules table below, name heuristic, shape regex, hash determinism, `parseTraceTag`. |
| `utils/twirp/hooks.go` | **modified** | Adds `TaggingConfig` struct, `protoTaggingConfigFromEnv()` helper, and `ProtobufFieldTagging *TaggingConfig` field on `HookBuilderConfig`. Nil means "consult env"; non-nil overrides. |
| `utils/twirp/hooks_test.go` | **new** | Coverage of `protoTaggingConfigFromEnv` (12 cases: flag precedence, case-insensitivity, env-name default, fallthrough for unknown values) and `BuildHookStack` (5 cases: nil-uses-env, explicit-overrides-env, prod default off, dev default on, explicit-on-in-prod). |

**Activation is automatic via env-name default** — every service that uses `BuildHookStack` with the zero-value `HookBuilderConfig.ProtobufFieldTagging` will install the interceptor whenever `DD_ENV != "prod"`. No code change required in `cmd/*/main.go` to turn it on for dev/beta. To force prod on, set `DD_TRACE_PROTOFIELD_TAGGING=on` on that deployment (or pass `&TaggingConfig{Enabled: true}` explicitly from the service's `main.go`). To force any env off, pass `&TaggingConfig{Enabled: false}`.

The fact that `BuildHookStack` returns `[]interface{}` (with the comment at `utils/twirp/hooks.go` explaining Twirp doesn't export the option type) means the interceptor option slots in without changing any call sites.

### Ordering vs ddtwirp.WrapServer

`ddtwirp.WrapServer` runs **outside** the Twirp server (it's an `http.Handler` wrapper at `cmd/brandscape/main.go:58`), so it creates the `twirp.handler` span before our interceptor runs. By the time our interceptor fires, `tracer.SpanFromContext(ctx)` returns the active twirp.handler span and adding tags on it lands on the same span Datadog already indexes. Confirmed by reading dd-trace-go's contrib/twitchtv/twirp source.

### Performance

- Walk is O(populated fields) per request. For `GetBrandsRequest` that's 2. For the largest request types in this proto (~10 fields) still trivial.
- Tag count per span stays well under Datadog's per-span tag limit (~1024); we add 2–10 per RPC.
- No allocations on the hot path beyond what protoreflect requires for `Range`.
- Negligible compared to the existing per-request middleware (body-read for logging at `utils/http/middlewares.go:120`).
- **Prod safety valve:** the per-env `Enabled` flag (see *Per-environment enable/disable* above) defaults to `false` in `env:prod`, so the cost above is paid only in dev/beta until §2 rollout step 3 has measured the delta on a beta instance. Until we explicitly flip it on, prod sees the no-op pass-through path — one boolean check per request, no reflection, no extra tags.

### Testing

1. **Unit** — feed synthetic `*GetBrandsRequest` values through the interceptor with a fake span; assert exact tag set. Cover:
   - empty list (count=0, no sample emitted)
   - small list (count + inlined values, no sample)
   - large list (count + sample of first 5)
   - small map (size + each k:v inlined, keys sorted for determinism)
   - large map (size + sample of first 5 sorted k:v pairs)
   - nil request, nil pointer field
   - field annotated `trace:skip` → presence marker only
   - field annotated `trace:hash` → 8-hex prefix, deterministic across runs
   - field name caught by Layer 2 heuristic (e.g. `customer_email`) without annotation
   - field name caught by Layer 2 but annotated `trace:allow` → value emitted
   - deeply nested message at depth > MAX_DEPTH → truncated with `…` marker
   - oversized strings (length + truncated value)
   - Layer 3 enabled: JWT-shaped value redacted
   - `TaggingConfig{Enabled: false}` → no tags emitted, no reflection performed (assert via a fake span that recorded zero `SetTag` calls)
   - `DD_TRACE_PROTOFIELD_TAGGING=on` with `DD_ENV=prod` → enabled (override wins over env default)
   - `DD_TRACE_PROTOFIELD_TAGGING=off` with `DD_ENV=dev` → disabled
2. **Local integration** — point a beta `rocket-brandscape-beta` instance at the change; hit it from a local client; confirm `@rpc.req.dataset_id:*` shows up in Datadog within minutes.
3. **Cardinality regression** — after enabling, query the Datadog facet panel for `@rpc.req.*` keys. None should have > a few hundred distinct values. If any does, it's a missed list/string-length case — bug.

### Rollout

The env-default policy (off in prod, on elsewhere) means the rollout is staged on the deploy side without needing branch-by-branch flag flips.

1. Merge to a beta-only deploy (`rocket-brandscape-beta`). Defaults to `Enabled: true` because `DD_ENV != prod`.
2. Watch the Twirp service's CPU and Datadog spans-per-minute for 24h — expect ≤1% CPU delta and identical span rate.
3. Verify the new tags appear and `@rpc.req.ids.count` is present but `@rpc.req.ids` (raw values) is not.
4. Promote the binary to `rocket-brandscape-main`. Prod still runs the no-op path because `DD_ENV=prod` — same binary, dormant interceptor.
5. After at least a week of clean prod metrics (no latency regression, no error-rate change), opt prod on by setting `DD_TRACE_PROTOFIELD_TAGGING=on` in the prod deploy manifest. Roll one service at a time; revert by unsetting the var. Once confident, change the env-default in code so the override is no longer required.
6. Once stable across services: this interceptor lives in `utils/twirp/`, so every other Twirp service in `cmd/*/main.go` that uses `BuildHookStack` picks it up the next time they redeploy. Communicate before that wave to give other service owners a chance to (a) audit their proto messages for PII fields they'd want to mark `trace:skip`, and (b) decide whether their service needs to stay opted-out via `DD_TRACE_PROTOFIELD_TAGGING=off`.

### Open questions

- **Response tagging.** Same machinery could tag response shape (e.g. `rpc.res.brands.count`). Useful for fan-out debugging but doubles the per-span overhead — defer until §1 follow-up shows we need it.
- **PII audit scope.** Layer 4 is described above as a per-service checklist; could automate as a `buf` lint plugin that fails CI if a string field matches the Layer 2 heuristic without an explicit `trace:` annotation. Out of scope for first delivery; worth scoping after rollout.
- **Error-only verbose mode.** Worth tagging more aggressively (e.g. larger SAMPLE_N, no truncation) when `status:error` — useful for debugging without paying cardinality cost on the happy path. Implementation: have the interceptor wrap the handler, and on error retroactively add `rpc.req.*.full` tags. Marginal additional code; defer until needed.
- **Per-service constant overrides.** `TaggingConfig` already carries `MaxStr`/`MaxListInline`/`SampleN`/`MaxDepth` so a noisy service can dial them down without touching `utils/twirp/`. Open question is whether we expose these via env vars too (cheap, opaque) or require code changes at the call site (explicit, reviewable). Leaning toward code-only until a real need lands.

---

## 3. Tech debt: environment distinguishability

### What works today

| Axis | Source | Notes |
|---|---|---|
| `env:` tag | `DD_ENV` env var, set in `experiments/release_helper/main.go:233-237` based on `-mode` flag | Two values: `prod` and `dev`. Plus a stray `env:production` (27k spans, launchpad only). |
| Service-name suffix | `-tag` flag in release_helper appended to base name from `resources/k8/<svc>-<mode>.json` | Suffix conventions vary per service — see audit below. |
| `@version` (custom attribute) | `DD_VERSION`, set in release_helper:225 | Build-date version, not a git ref. Multiple versions live concurrently during rolling deploys. |
| `image_tag` (k8s infra tag) | Auto from container image label | Mirrors `@version`. |
| `kube_namespace` / `kube_deployment` | k8s, auto-tagged by Datadog agent | The most precise per-deployment identifier. |

### What's missing

1. **No git branch tag.** Cannot go from a Datadog span back to a branch without external bookkeeping.
2. **No git SHA tag.** Same problem at finer granularity.
3. **The service-name suffix has no documented convention** — it's whatever string the CI flow passes as `-tag`.

### Plan (a) — augment release_helper

**Drafted on `feature/datadog-augmentation`.** `experiments/release_helper/main.go` (+22):

- Two new flags: `-branch` (default empty) and `-sha` (default empty).
- `DD_TAGS` now composed by a small `buildDDTags(branch, sha string) string` builder instead of the hardcoded `"platform:rocket"` string; `git.branch` and `git.commit.sha` are emitted only when the flags are non-empty.
- Existing CI flows that don't pass the new flags produce the identical `DD_TAGS` value as before (`platform:rocket`) — zero behavior change for current invocations.

After the build pipeline starts passing the flags, queries like `@git.branch:"feature/swo-1234"` and `@git.commit.sha:abc1234*` will work directly. The `git.*` namespace matches the convention dd-trace-go uses elsewhere for source-control attribution; Datadog's CI Visibility product also indexes it.

### Audit (b) — suffix-inconsistency findings

Live data from Datadog, last 7 days, grouped by service then by env. The release_helper at line 213 appends `-<tag>` to the base service name; the tag value is whatever CI passes. Resulting variants:

| Base | Variants live | Span count (7d) | env breakdown |
|---|---|---:|---|
| `rocket-metrics` | `-main` | 470k | prod 80k + dev 390k |
| `rocket-compat` | `-main` | 150k | prod 67k + dev 83k |
| `rocket-brandscape` | `-main` | 140k | prod 73k + dev 67k |
| `rocket-events` | `-main` | 119k | prod 52k + dev 67k |
| `rocket-preference` | `-main` | 86k | prod 48k + dev 38k |
| `rocket-entitlement` | `-main` | 70k | prod 34k + dev 36k |
| `rocket-lift` | `-main` | 33k | dev 33k only |
| `rocket-audiences` | `-main`, `-beta` | 132k + 31k | -main split prod/dev; -beta in dev only |
| `rocket-filters` | `-main`, `-beta` | 67k + 5k | -main split prod/dev; -beta in dev only |
| `rocket-allocation` | `-main`, `-prod` | 65k + 9k | both partially in prod |
| **`rocket-authz`** | **`-main`, `-dev`, `-prod`, `-beta`** | **425k + 30k + 30k + 12k** | **four-way split** |

Two distinct problems surface:

**Problem 1: `-main` runs in *both* `env:prod` and `env:dev`.** For nearly every service, `rocket-X-main` accounts for a significant share of `env:dev` spans. This means **service-name suffix is not a reliable proxy for environment** — you must filter on `env:` to be sure. Anyone writing a Datadog query that assumes "`-main` = production" is wrong. Likely root cause: both prod and dev CI flows pass `-tag main`; they're separated only by `DD_ENV`.

**Problem 2: ad-hoc tag values cause variant sprawl.** `rocket-authz` has four suffixes (-main, -dev, -prod, -beta), `rocket-allocation` has two prod-style names (-main and -prod). These reflect historical CI pipelines that passed `-tag prod`, `-tag dev`, etc. Each duplicate variant fragments per-service metrics and dashboards.

### Recommendations

In priority order, smallest-blast-radius first:

1. ~~**Land plan (a) in this branch** to make branch/SHA queryable. Low risk, opt-in.~~ **Drafted** on `feature/datadog-augmentation`. Remaining: CI pipeline change to pass `-branch`/`-sha` (see *Pending actions* below).
2. **Document the canonical `-tag` value** in `release_helper`. Recommended: drop the suffix entirely for the canonical deploy (pass `-tag ""` or omit it). The k8s configs already use bare names (`rocket-authz`, `rocket-brandscape`). The suffix was originally for feature-branch isolation; using it for prod/dev distinction conflates concerns. Distinguish prod/dev via `env:` only — that's the dd-trace-go UCS convention.
3. **Migrate `rocket-authz` to a single canonical name.** Run the new and old in parallel for a week to let dashboards catch up, then retire `-dev`, `-prod`, `-beta`. Same approach for `rocket-allocation-prod` → fold into `rocket-allocation-main`.
4. **Fix the `env:production` typo** on the `launchpad` service (27k spans/week). Out of scope for the rocket repo; file with the launchpad owner. The release_helper code in rocket only ever emits `prod` or `dev`, so the issue is launchpad's own deployment config.

Each migration above can ship independently — none block the §2 protobuf-tagging work.

### Pending actions

External work the drafted code doesn't yet take care of:

- **CI owner:** update the build pipeline to pass `-branch "$BRANCH" -sha "$GITHUB_SHA"` (or equivalent for the actual CI variables) to `release_helper`. Until this lands, `git.branch` / `git.commit.sha` tags are absent in Datadog even after `feature/datadog-augmentation` merges.
- **Per-service activation (§2):** decide first beta service (recommended: `rocket-brandscape-main` against `env:dev`), reconcile the `TaggingConfig`/env-var drift noted in *Status*, then flip the flag and verify cardinality before promoting to prod.
- **Authz owner:** schedule the 4-variant → 1 consolidation (recommendation #3 above).
- **Launchpad owner:** fix the `env:production` typo (recommendation #4 above).

### Open questions

- Should the recommended canonical strip `-main` from all rocket service names? Aligns with Datadog UCS, but breaks every saved monitor/dashboard that pins to `service:rocket-X-main`. Migration cost is real. The doc-only fix (recommendation #2) is the cheap first step that prevents *new* services from inheriting the pattern.
- For feature branches: should the `-tag` continue to suffix the service name (creating `rocket-X-feature-swo-1234`), or only set `git.branch` and keep the service name canonical? Suffix forces dashboards to be parameterised; bare service plus `git.branch` filter is cleaner. Pick one before encouraging more feature deployments.
