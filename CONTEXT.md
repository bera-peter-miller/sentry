# Sentry — Domain Glossary

Working vocabulary for the Sentry project. Terms here should be used consistently across code, docs, and conversations. This file is a glossary, not a spec — no implementation details.

## Sentry

An **agentic regression-testing platform**. Given a target system, Sentry synthesizes realistic [[session]]s — Playwright scripts an agent authors from observed traffic, the target's data catalog, and a crawl of its [[public interface]] — and runs them against the system to find [[regression]]s that traditional per-endpoint tests miss.

The *primary* deliverable is regression finding. Mapping (topology, data catalog) is instrumental — it exists to enable realistic [[session synthesis]]. Not a documentation tool, not an API-catalog product.

## Public interface

The deployed-facing surface of a system: web UI (crawled via Playwright), and externally-callable APIs (HTTP, GraphQL, twirp). Not internal function boundaries or private packages.

**Principle**: at *runtime*, Sentry interacts with the [[target environment]] *only* through the public interface. It does not read source code, run indexers, or depend on internal telemetry beyond what the public interface exposes (introspection, `/version`, etc.). Rationale: portability across orgs, minimum security ask, and consistency — we test what users see.

Source-code access, if any, is confined to an *inference-time* onboarding step (proposing invariants from code) and is opt-in per target. Never a runtime dependency.

**Scope of the inference-time exception in v1**:
- **Backend / resolver source** — allowed, opt-in per target. Feeds the `code-derived` invariant tier. Safety net: the [[validation gate]] rejects invariants that don't hold in observed traffic, bounding LLM misread damage.
- **Frontend source** — *not* allowed in v1. Rationale: v1 has no UX-flow invariants, frontend code carries higher bias risk (encoded workarounds, deliberate contract divergences), and LLMs are less reliable at reasoning about React state flow than about typed resolvers. Reconsider in v2 *only if* UX-flow invariants prove out, and grant per specific use case — do not preemptively relax the rule.

## Topology

A machine-readable map of a target system's [[public interface]]: entry points, callable operations, and — where inferable — the state transitions between them (e.g. "create audience" → "search returns it" → "archive" → "search excludes it"). Built by crawling from a URL — this crawl is the **site crawl** [[synthesis source]]. Consumed by the session-authoring agent (see [[session synthesis]]) and the [[oracle]].

## Session (a.k.a. Workflow, Scenario)

The unit of testing. A **sequence** of operations against the [[target system]] with an intent (e.g. "audience lifecycle: create → search → archive → search-again"), authored as a Playwright script. Sentry tests sessions, not isolated requests, because the bug data shows that most defects only manifest across an operation sequence.

Every session is produced by [[session synthesis]] — there is no "replay the raw trace as-is" path. An agent authors the session's script from one or more [[synthesis source]]s, run under a specific [[user persona]].

## Regression

A change in behavior that a user would consider a defect. Based on bug-data analysis (100 most-recent resolved bugs across SWO/BOOM), Sentry targets three classes:

- **Behavioral / logic regressions** — response is well-formed but semantically wrong. E.g. `SearchAudiences` returning archived audiences (SWO-3811). Existing tests miss these because assertions can't anticipate novel inputs.
- **UX regressions** — a UI workflow silently breaks (dialog stuck, modal state wrong, "No Data" hang). E.g. SWO-3651. Common in the Launchpad frontend.
- **Cross-service / integration regressions** — a change in one service breaks a downstream consumer that wasn't in the same PR. E.g. the Node-Graph → Go migration fallout (SWO-3694, SWO-3727/28).

Explicit **non-targets**: schema/contract violations already caught by codegen; pure performance regressions (nice-to-have byproduct, not the point). Hard errors (5xx, panics) were originally scoped out here on the assumption that unit/integration tests already catch them — but a customer-reported production hard error is direct evidence that assumption doesn't hold universally, so hard errors are back in scope via [[baseline check]] rather than excluded.

## Session corpus

The cached set of real traffic records extracted from Datadog traces (trace-clusters — multiple spans sharing a `request_id`/user session). Not a set of [[session]]s — nothing in the corpus is itself executed. Serves double duty:
1. Ground truth for the [[validation gate]] — candidate invariants are checked against the corpus's recorded requests/responses, not run against a live target.
2. The **observed traffic** [[synthesis source]] — raw material an agent draws on to author realistic sessions.

**In v1, Sentry runs no LLM at runtime** — the agentic behavior lives entirely at *inference* time (proposing invariants, and authoring sessions via [[session synthesis]]). The only thing Sentry ever executes against a live [[target environment]] is an authored session (a Playwright script) — runtime is deterministic run + check.

## Session synthesis

The **only** way a [[session]] comes to exist. An agent authors a session's Playwright script from one or more [[synthesis source]]s plus a [[user persona]] plus a goal — either a known critical path re-run under a new persona, or a new sibling path the agent proposes off an existing one.

**No LLM at execution time**: synthesis happens once, at inference time (the agent writes the script); running that script afterward — possibly many times, across personas, during [[hardening lifecycle]] — is deterministic, LLM-free execution. See [[Sentry]].

## Synthesis source

The raw material a [[session synthesis]] agent draws on to author a session. A session draws on one or more of three kinds, chosen based on what's available for the [[target system]]:

- **Observed traffic** — the [[session corpus]]'s cached Datadog trace-clusters. Informs realistic *operation sequences* a real user actually performed.
- **Data catalog** — a crawl of the target's database schema plus its underlying data. Informs realistic *entities and values* to test with (e.g. a real brand ID with a real subscription, not a placeholder).
- **Site crawl** — a crawl of the target's [[public interface]] starting from a URL. Produces the [[topology]]; informs *what operations and pages exist* to test at all — the only source available for a target with no traffic or data history yet.

## Data catalog

A crawled snapshot of a target system's database schema and underlying data. One of the three [[synthesis source]]s — exists specifically to give a session-authoring agent real entities and values to test with, rather than guessing at plausible-looking placeholders. Distinct from the [[session corpus]] (which is *traffic*, not *data*) and from [[topology]] (which is the *interface*, not the *data behind it*).

## Oracle

The pass/fail rule that decides whether a [[session]] run revealed a [[regression]]. The oracle checks two things against the session's operations and responses: the always-on [[baseline check]], and the set of adopted [[invariant]]s.

## Baseline check

An always-on check for hard failures — Playwright assertion failure, frontend `pageerror`/console error, backend 5xx/Twirp-error — run against **every** [[session]], with no authoring or opt-in required. Unlike an [[invariant]], a baseline check is never proposed by an LLM and never goes through the [[validation gate]] — it's built into the [[oracle]] itself, present from session one, and always maximally trusted (no [[confidence tier]] needed). Exists because hard errors are not reliably caught elsewhere for every session — see [[regression]]'s note on why that assumption doesn't hold universally. A violation always produces a [[finding]].

## Invariant

A predicate that must hold over a [[session]]'s operations and responses, represented as a structured JSON document in the Sentry **[[invariant DSL]]**. Sentry v1 restricts invariants to a small closed set of **shapes**:

- **Filter** — "`SearchAudiences` never returns entries where `archived == true`" (SWO-3811)
- **Sequence** — "after `Archive(X)`, subsequent `Get(X)` returns `archived == true`; list-ops exclude X"
- **Numerical** — "reservation brand count == `len(selectedBrands)`" (BOOM-2141)
- **Contract** — response conforms to the GraphQL/twirp schema at a given commit
- **Consistency** — the frontend's rendered state (correlated to the backend response via request-id) matches what the backend actually returned, or vice versa — e.g. the backend returns valid audience data but the UI renders nothing

Consistency invariants are a different failure mode from [[baseline check]]: a baseline check catches a hard crash; a consistency invariant catches a *quiet* mismatch where neither side errored.

Deferred (v2+): UX-flow, freeform semantic (LLM-as-judge). Representation not yet decided.

Every invariant carries **attribution**: `{source, commit-hash, adoption-ts, sessions-validated}`. Every invariant carries a **confidence tier** (see [[validation gate]]).

## Validation gate

The rule for graduating a candidate invariant to an *adopted* invariant that the [[oracle]] enforces. Every non-schema candidate must pass a check against **observed traffic**: does the predicate hold for ≥N traffic records in the [[session corpus]] (target: 500)? Outcomes:

- **0 violations** → adopt.
- **All violations** → discard (the source misread the system).
- **Mixed (some violations)** → **do not auto-adopt**. Route to the [[triage queue]]: either a pre-existing production bug or a wrong invariant. Human classifies.

**Consequence**: v1 has zero coverage for [[cold path]]s. Accepted trade-off for near-zero false-positive rate.

This is a pattern, not a one-off rule: the same *don't trust it until it proves stable* logic gates newly-authored [[session]]s too — see [[hardening lifecycle]]. The subject differs (an invariant vs. the session itself) but the shape is the same: repeated favorable evidence before a signal is allowed to act.

## Hardening lifecycle

The [[validation gate]] pattern applied to a newly-[[session synthesis|authored]] [[session]] rather than to a candidate invariant: a new session starts in **draft** and must pass 5 consecutive clean runs across ≥2 distinct [[user persona]]s before it graduates to **trusted**. Requiring 2+ personas specifically catches a session that's stable for one entitlement/dataset shape but flaky under another — the class of bug Sentry exists to find, not an artifact of a bad script.

Only a **trusted** session's failures become [[finding]]s that reach the [[finding router]]. A **draft** session's failures go to [[quarantine]] instead — the equivalent of an invariant's mixed validation-gate outcome going to the [[triage queue]] rather than auto-adopting.

When the same session is run across multiple personas during hardening (or afterward, in ongoing regression runs), resulting findings that share a root-cause key (critical path + failing operation + error type) are grouped into one before reaching the [[finding router]] — annotated with the reproduction count across personas — rather than producing one near-identical finding per persona.

## Quarantine

Where a **draft** session's failures are held during [[hardening lifecycle]]. Visible in a summary as "unconfirmed — still hardening," not discarded — so a real bug surfaced early isn't lost if the session later stabilizes and the failure recurs — but nothing quarantined reaches the [[finding router]] until the session graduates to trusted.

## Confidence tier

Each adopted invariant carries one of:
- `structural` — a built-in [[baseline check]], not proposed by anyone. Always trusted, never demoted.
- `schema` — derived from GraphQL/twirp type system. Structural, always trusted.
- `observed` — derived from statistical regularities in Datadog traffic. High trust.
- `code-derived` — LLM-proposed from resolver code + SCIP context. Medium trust.
- `bug-derived` — LLM-proposed from Jira issue + linked PR. Medium trust.

Tier is exposed in every alert so devs can weight the signal.

## Cold path

A resolver / operation with insufficient observed traffic to run the [[validation gate]]. Deliberately uncovered in v1. Candidates targeting cold paths sit in a "pending validation" bucket until traffic accumulates.

## Triage queue

The human-review surface for anything staged rather than auto-acted on. Rendered as an interactive Artifact (sortable/filterable), not a static report — a human needs to skim and prioritize many staged items quickly, which a Markdown dump or a throwaway Jira/Confluence structure both make harder. Two kinds of item land here:

- A candidate **invariant** with a mixed [[validation gate]] outcome — "this invariant fails on 10/500 sessions: pre-existing bug, or wrong rule?" Human classifies.
- A grouped, drafted-ticket [[finding]] awaiting file/reject — see [[finding router]]'s ticket-drafting action.

Both are the same shape of item: something the system refuses to auto-resolve because the evidence is ambiguous (mixed invariant outcome) or the action is consequential (filing a ticket). A Sentry *deliverable*, not just plumbing.

## Finding

An emitted regression signal: one adopted [[invariant]] (or a [[baseline check]]) violated during one [[session]] run. Every finding **must** be fully classified — Sentry refuses to emit an unclassified finding. Required classification fields:

- **Shape** — filter / sequence / numerical / contract / consistency / baseline (from the invariant's DSL kind, or `baseline` for a [[baseline check]])
- **Confidence tier** — structural / schema / observed / code-derived / bug-derived (from the invariant's adoption path)
- **Service** — the owning service, taken from the Datadog span the operation was recorded against (free, no source access needed)
- **Version / build SHA** — of the [[target environment]] when the finding was produced
- **Attribution refs** — the invariant's source (resolver commit, trace-cluster, Jira key), the session's [[synthesis source]](s), and the run ID of the failing execution

There is no separate "candidate issue" concept: a finding is exactly this, gated by [[hardening lifecycle]] instead of (only) the invariant's own [[confidence tier]] — a draft session's would-be findings are held in [[quarantine]] and never emitted as findings at all.

## Finding router

The operator-configurable routing table that maps `(shape, tier, service)` — plus optional custom predicates — to one or more actions (dashboard entry, Slack notify, GitHub issue, email, **draft ticket**). Lives in the Sentry dashboard, not in code. Ships with sensible defaults:

- `schema` violation, any service → GitHub issue
- `observed` violation, any service → GitHub issue + Slack
- `code-derived` violation → Slack with "confirm regression → file issue" button
- `bug-derived` violation → dashboard entry + weekly digest
- **draft ticket** — drafted via a human-safe, write-disabled prepare-mode agent, then staged in the [[triage queue]] for a human to approve or reject. Not a default for any particular tier/shape out of the box — an operator opts a service into it (e.g. rocket/launchpad's operator, given its volume of agent-invented sessions, routes most tiers here instead of straight to GitHub/Slack).

but operators can rewrite per service (e.g. `service:metrics → Slack #metrics-team`, `service:launchpad-ui → dashboard-only`). New Sentry deployments start in **shadow mode** (all rules force `dashboard-only`) until the operator opts in to auto-actions.

**Explicit non-routing-goal in v1**: no rule can produce a *merge-blocking* action. Blocking is deferred to v2 and must be opt-in per invariant, not blanket. Ticket drafting is never a fully-autonomous file either — the drafting agent has no ticket-creation tool at all; only the final approved write needs a human, but that gate is non-negotiable.

## Invariant DSL

A small structured JSON language, one schema per invariant shape (filter, sequence, numerical, contract, consistency). LLM-derived invariants are emitted via structured-output APIs, not freeform text. Evaluated by a deterministic checker — no LLM in the loop at evaluation time. [[Baseline check]]s are not part of this DSL — they're built into the [[oracle]] directly, not authored. Explicitly not Turing-complete; expressiveness is bounded by design to keep the checker trustworthy and the invariants reviewable. The DSL is versioned; stored invariants either evaluate under the current version or migrate explicitly.

Every invariant may carry an optional **`when` guard** — a predicate over the request context (e.g., `request.user.role != 'admin'`) that scopes the invariant. This is what enables [[refinement]] instead of retirement: a 490/500 candidate becomes a 500/500 refined candidate with the right guard.

**Non-goal**: an LLM-as-judge escape hatch. The LLM is a *proposer* (writes DSL); it is never a *checker* (evaluates responses).

## Refinement

The alternative to retirement for a partially-validated candidate invariant. When the [[triage queue]] shows a mixed outcome, an operator can classify the violating sessions ("these 10 are all admin users") and Sentry asks the LLM to propose a refined invariant with a `when` guard. The refined invariant re-runs the [[validation gate]]. If it passes cleanly, adopt. Refinement is the primary self-improvement lever — it converts "the LLM was almost right" into "the LLM was right."

## Decision log

Every state change to an [[invariant]], a [[session]]'s [[hardening lifecycle]] status, a [[finding]], the [[triage queue]], or [[finding router]] config is an **append-only decision record** — `{who, when, action, reason, prior-state}` — not a mutation of the underlying entity. Nothing is ever silently overwritten; the current state of any entity is derived from replaying its decision log.

Rationale: enables full audit, safe reversal, and post-hoc analysis — for invariants ("this invariant was dismissed 5 times before catching a real bug — was the dismissal justified?") and identically for sessions ("this session was quarantined 3 times before graduating to trusted, then caught a real bug in month 2 — was quarantining it early actually right?").

## Reversal

Any decision in the [[decision log]] can be **reversed** by an authorized operator. Reversal is *itself a new decision record*, not an erasure — it references the reversed decision and states a reason.

- Reversal that changes an invariant's active status (adopt / retire / refine) **triggers a fresh [[validation gate]] run** against the current [[session corpus]].
- Reversal that changes a session's [[hardening lifecycle]] status (trusted ↔ draft) **triggers a fresh hardening run** across personas.

Both exist to prevent putting the system in an incoherent state — an adopted invariant or a trusted session should never sit at a status the current evidence doesn't support.

Some records are semantically sticky even after reversal: e.g., a `confirmed_regression` count survives an invariant being un-retired, because the historical bug did happen.

## Authentication

Sentry has a simple authentication layer, not authorization. Every user with dashboard access has the same "operator" powers. Login exists **solely to attribute [[decision log]] entries** — the `who` field must be a real identity, not anonymous. Recommended implementation: OAuth against the org's existing IdP (GitHub / Google Workspace / Okta), no local user management, no roles table. Cheap to add, and it makes every dismissal / retirement / reversal traceable to a person.

## Governance surface

The set of dashboard UIs that expose the [[decision log]] and let operators tune policy without a code deploy. v1 must include:
- **Thresholds view**: current demotion / retirement thresholds per confidence tier, editable. Enforces "schema requires many more dismissals to demote than code-derived."
- **Dismissal-with-reason enforcement**: dismissal UI requires a free-text reason for `schema` and `observed` tiers; lower tiers allow one-click.
- **Retirement audit view**: per-invariant decision log rendered as a timeline (adopted → refined → dismissed 3× → retired → restored → adopted).
- **Reversal controls**: any operator can propose a reversal on any decision; reversal is recorded and (where relevant) triggers re-validation.
- **[[Finding router]] config**: routing rules editable, versioned via the decision log.

## Feedback loop

The set of mechanisms by which Sentry improves over time from operator interactions. All are v1:

1. **Negative-example prompt injection** — retired invariants + their reasons are injected into future LLM proposals as few-shot negative examples. The LLM stops repeating the same mistakes.
2. **Refinement over retirement** — see [[refinement]].
3. **Confirmation-driven tier movement** — invariants track `fires`, `confirmed_regressions`, `dismissed`, `refined` counts. Confirmed regressions promote confidence tier; excessive dismissals demote. Asymmetric thresholds by tier prevent self-reinforcing wrong behavior on high-confidence tiers (`schema` / `observed`).
4. **Corpus refresh + stale detection** — as new [[session corpus]] traffic arrives, re-validate adopted invariants. Drifts uncorrelated with deploys → likely stale; drifts correlated with a specific deploy → likely a regression Sentry should have caught.

**Anti-feedback safeguards** (also v1):
- Dismissal-with-reason mandatory for `schema` and `observed` tiers — no one-click dismissals for high-confidence alerts.
- Every retirement leaves an audit record. If an invariant catches a bug in month 12 that was also dismissed in month 3, Sentry flags the historical dismissal as suspect.

## User persona

Every [[session]] runs as an explicit persona — a synthetic user/entitlement profile the [[session synthesis]] agent selects. When a session's [[synthesis source]] includes observed traffic, the source trace's real user permissions/tenant/behavior are the natural default persona to reuse; when synthesizing from the data catalog or a site crawl alone, the agent must pick one from what's available, since there's no trace to inherit from.

**Provisioning is not part of session synthesis or session execution.** In v1, personas are a fixed, operator-supplied pool — a small catalog of pre-built credentials (e.g. "admin-user", "free-tier-user", "enterprise-user") handed to Sentry during onboarding, the same way [[target environment]] access is. A session's script never calls the target's own account-management APIs to create its own persona; it only ever selects from the pool it's given. Dynamic, on-demand persona creation is deferred to v2's [[user controller]].

## Target system

The system under test. Initially and for the indefinite future: the Rocket (backend) + Launchpad (frontend) pair. Sentry is deployed **fully self-hosted inside the target org**; no SaaS component, no cross-tenant concerns. If the product ever generalizes to other orgs, each org runs its own instance — a control-plane / data-plane split is deferred indefinitely.

## Target environment

The concrete deployment Sentry sends [[session]]s to. **Sentry is environment-agnostic** — it is a client, not an owner, of the environment. Provisioning, data seeding, and lifecycle of the target environment are the *operator's* responsibility, not Sentry's.

Recommended: a [[mirror environment]]. Not recommended for automated runs: production, or shared staging (data-corruption risk, performance risk to real users). Exception: pointing Sentry at real staging/dev for one-off investigation of a known bug is fine.

## Mirror environment

An isolated copy of production (or staging) data, provisioned by the operator. Recommended target for automated Sentry runs because Sentry is **destructive** — it mutates state as part of realistic sessions. A mirror gives Sentry freedom to run without corrupting real data or degrading real performance.

Data-mirroring mechanism is out of scope for Sentry (Postgres dump, ES snapshot, logical replication — operator's choice). Sentry only requires that the mirror's public-interface surface matches the production one closely enough that invariants derived from prod traffic still apply.

**Consequence**: Sentry ships without any "environment management" component. Its interface to the world is "here's a base URL / auth material — go." This holds even for [[session]]s that need a freshly-provisioned, isolated environment to run their writes safely (e.g. dynamically-provisioned synthetic users) — in v1, a human operator provisions that environment ahead of time, the same as for any other target environment.

## Operator tooling (v2+)

Deferred. A v1 session's environment is provisioned by a human, per [[target environment]]'s standing rule. v2+ would add a layer, sitting alongside [[session synthesis]] rather than inside the runtime, that provisions an environment on the operator's behalf — e.g. spinning up a scoped, disposable stack seeded from a snapshot, matched to whatever a specific session needs — and then hands the runtime a base URL exactly as a human operator would. The runtime's [[target environment]] contract does not change: it still can't tell the difference between a human-provisioned mirror and a self-provisioned one.

## User controller (v2+)

Deferred. A distinct concept from [[operator tooling (v2+)]] — that layer provisions whole environments (infra, a base URL); the user controller manages the lifecycle of individual [[user persona]]s within an environment (create / reset / modify / remove), via the target's own account-management APIs. Different concern, different output shape (persona credentials, not a base URL) — kept as its own concept rather than folded into operator tooling.

In v1, personas are a fixed operator-supplied pool with no lifecycle tooling at all (see [[user persona]]). The user controller is what brings dynamic, on-demand persona creation back in v2: mint-and-discard-per-session is expected to remain the primary hot path, with full CRUD also available for operator-facing maintenance outside that hot path. Exact mechanics (e.g. whether automatic end-of-session discard is the same primitive as a manual operator-initiated remove) are intentionally not designed yet — this gets scoped once v1 ships, not speculatively now.
