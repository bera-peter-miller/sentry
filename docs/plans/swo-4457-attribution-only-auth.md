# SWO-4457 — Attribution-only authentication, implementation plan

`readiness: implementation-ready`

## Context

[SWO-4457](https://beraai.atlassian.net/browse/SWO-4457) ("[sentry] Attribution-only
authentication") is the next story after the walking skeleton (SWO-4456, merged in
PR #4). The walking skeleton stood up `backend/` end to end but stubbed every
`decision_log.who` value to the literal string `"system"`
(`backend/src/runs/service.ts:109-114`) with an explicit comment deferring real
identity to this story. CONTEXT.md's Authentication section (line 196-198) and the
PRD (`docs/prd/sentry-v1.md:38,111,130`) are unambiguous about scope: Sentry's auth
is **attribution-only** — every dashboard user has equal "operator" power, there is
no roles/authorization tier, and login exists solely so `decision_log.who` is a
real, traceable identity instead of an anonymous/stubbed one.

Three decisions were confirmed with the user before writing this plan (session
research + `AskUserQuestion`, since none of these were derivable from code or the
ticket):

1. **OAuth provider: Google Workspace** (ticket names GitHub/Google
   Workspace/Okta as options without picking one).
2. **Auth gate scope: all routes**, not just the dashboard. The AC's literal text
   only names `GET /findings`, but `POST /target-environments/:id/runs` is the
   route that actually writes the `decision_log` row needing a real `who` — if it
   stayed open, runs could still be triggered with no identity to attribute,
   defeating the story's purpose.
3. **Implementation approach: `@fastify/oauth2` + `@fastify/secure-session`**
   (official Fastify plugins) over hand-rolling the OAuth code-exchange and
   cookie-signing — less custom security-sensitive code to write and review, even
   though the walking skeleton generally favored minimal/hand-rolled dependencies
   elsewhere (bare `playwright`, hand-rolled HTML).

**Source:** Jira ticket SWO-4457 (no local research report exists for this story;
the ticket + a live codebase exploration are the source of truth), plus
`docs/plans/swo-4456-walking-skeleton.md` for prior context.

**Standards applied:** none — this repo has no `standards_dir`/`workflows_dir`
configured (same as the walking-skeleton plan).

## Design resolutions

- **Test double: `fixture-idp`.** No fake-OAuth-provider double exists yet, and
  hitting real Google in tests isn't viable. The repo already has exactly this
  pattern for Rocket/Launchpad (`fixture-target`, a small standalone Fastify app
  toggled via query params) — this plan adds an analogous `fixture-idp` that
  mimics Google's `authorize` / `token` / `userinfo` endpoints, driven by a
  `login_hint` query param that picks a seeded fixture identity. `@fastify/oauth2`'s
  host URLs and the userinfo URL are made env-overridable so tests/CI point at
  `fixture-idp` instead of real Google, while production defaults to Google's real
  endpoints.
- **Domain restriction.** Any Google account can complete OAuth, not just org
  members — and since there's no roles table, every logged-in user gets full
  operator power (including registering target environments with real auth
  material). This plan restricts login to one allowed Workspace domain via
  `email_verified === true && email.endsWith('@' + ALLOWED_GOOGLE_DOMAIN)`,
  checked against the userinfo response fetched directly from Google over TLS with
  the access token Sentry itself just received from Google's token endpoint (not a
  client-supplied credential). This is a deliberate simplification over decoding
  and verifying the signed ID token's `hd` claim (which would need a JWKS fetch +
  `kid` rotation handling) — recorded as an accepted risk below, not a silent
  shortcut.
- **Auth gate.** A single `onRequest` hook on the root `app` instance (there's no
  route-plugin encapsulation anywhere in this codebase — every route file is a
  plain function invoked directly on `app` — so the hook self-exempts by path
  rather than relying on encapsulation). `/auth/*` stays public; everything else
  requires `request.session.get('user')`. Browser-facing requests (`Accept:
  text/html`) get redirected to `/auth/login/google`; everything else (bare
  `curl`, JSON API calls) gets `401 {error: "authentication required"}`.
- **No users table, no server-side session store.** The `@fastify/secure-session`
  cookie carries `{ email, name }` directly, set once at callback time from the
  userinfo response. Nothing new is persisted to Postgres — matches "no local user
  management" literally. `who` is written as the bare email string (fits the
  existing `decision_log.who TEXT NOT NULL` column, is a real traceable identity
  on its own).
- **Config**: new env vars `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`,
  `ALLOWED_GOOGLE_DOMAIN`, `SESSION_SECRET` (32-byte hex), `PUBLIC_BASE_URL`
  (default `http://localhost:${PORT}`), plus test-mode overrides
  `GOOGLE_OAUTH_AUTHORIZE_HOST` / `GOOGLE_OAUTH_TOKEN_HOST` / `GOOGLE_USERINFO_URL`
  (default to real Google, e2e test points them at `fixture-idp`). These are
  operator-supplied deployment config, same treatment as `target_environments`'
  `auth_material` — the actual domain/client-id values are not this plan's concern
  and don't block implementation.

## Step-by-step plan

### U1 — Add auth dependencies
**Do:** Add `@fastify/oauth2`, `@fastify/secure-session`, `@fastify/cookie`
(explicit direct dep, both plugins rely on cookie parsing — pin directly rather
than relying on a transitive peer) to `backend/package.json`.
**Files:** `backend/package.json`, `backend/package-lock.json`
**Standards:** none
**Depends on:** —
**Acceptance check:** `npm --prefix backend install` succeeds; `npm --prefix
backend run typecheck` still passes (no code changes yet, just deps).

### U2 — `AuthenticatedUser` type + request/session augmentation
**Do:** Add `AuthenticatedUser { email: string; name: string }` to
`backend/src/types.ts` (alongside the existing `Finding`/`Run` types). Add
`backend/src/auth/types.ts` doing `declare module 'fastify' { interface
FastifyRequest { user?: AuthenticatedUser } }` and `declare module
'@fastify/secure-session' { interface SessionData { user?: AuthenticatedUser } }`
so both `request.user` and `request.session.get('user')` are typed, no `any`.
**Files:** `backend/src/types.ts`, `backend/src/auth/types.ts`
**Standards:** none
**Depends on:** U1
**Acceptance check:** `npm --prefix backend run typecheck` passes with both
declarations in effect.

### U3 — `fixture-idp` test double
**Do:** A bare Fastify app (hand-rolled, matching `fixture-target`'s style — no
new deps) with three routes mimicking Google: `GET /o/oauth2/v2/auth`
(authorize — reads `login_hint` to pick a seeded fixture identity, mints a
single-use opaque code, redirects to `redirect_uri?code=...&state=...`, echoing
`state` back unchanged); `POST /oauth2/v4/token` (parses
`application/x-www-form-urlencoded` via `addContentTypeParser` + `URLSearchParams`
— Fastify has no built-in parser for this content type — looks up the code,
returns `{access_token, token_type: 'bearer', expires_in}`; does not validate
`client_id`/`client_secret`, since it's a non-security-relevant stand-in and
skipping this avoids keeping two processes' env vars in sync); `GET
/oauth2/v2/userinfo` (reads `Authorization: Bearer <token>`, returns
`{email, email_verified, name}` for the identity tied to that token). Seed two
fixture identities: one in-domain (`alice@example-org.com`) and one out-of-domain
(`mallory@gmail.com`), to drive both the happy path and the domain-restriction
test. Fixed default port (env-overridable via `FIXTURE_IDP_PORT`), new
`fixture-idp` npm script.
**Files:** `backend/fixture-idp/server.ts`, `backend/package.json` (new script)
**Standards:** none
**Depends on:** —
**Acceptance check:** manual curl walkthrough — hit authorize with a
`redirect_uri`/`state`/`login_hint`, follow the 302, POST the code to
`/oauth2/v4/token`, GET `/oauth2/v2/userinfo` with the returned token, confirm it
echoes the right fixture identity for both seeded identities.

### U4 — OAuth2 + secure-session wiring (routes)
**Do:** `backend/src/auth/session.ts` registers `@fastify/secure-session` with
`key: Buffer.from(process.env.SESSION_SECRET, 'hex')`, `cookie: { httpOnly: true,
path: '/' }`. `backend/src/auth/googleOAuth.ts` registers `@fastify/cookie` then
`@fastify/oauth2` (`name: 'googleOAuth2'`, `credentials.auth` built from the
`GOOGLE_OAUTH_*` host-override env vars, falling back to
`fastifyOauth2.GOOGLE_CONFIGURATION`'s real values; `startRedirectPath:
'/auth/login/google'`; `callbackUri:
`${PUBLIC_BASE_URL}/auth/callback/google``), and defines two routes: `GET
/auth/callback/google` (calls `getAccessTokenFromAuthorizationCodeFlow`, `fetch()`s
`GOOGLE_USERINFO_URL` with the bearer token, applies the domain check from the
Design resolutions section — on pass, `request.session.set('user', {email,
name})` and redirect to `/`; on fail, `403` and no session cookie set) and `GET
/auth/logout` (`request.session.delete()`, redirect to `/auth/login/google`).
**Files:** `backend/src/auth/session.ts`, `backend/src/auth/googleOAuth.ts`
**Standards:** none
**Depends on:** U1, U2, U3 (needed to verify against locally)
**Acceptance check:** manual walkthrough against `fixture-idp` in a real browser —
`/auth/login/google?login_hint=alice@example-org.com` redirects through
`fixture-idp` and back with a session cookie set; the same with
`login_hint=mallory@gmail.com` results in `403` and no cookie.

### U5 — Global auth gate hook
**Do:** `backend/src/auth/gate.ts` exporting the `onRequest` hook described in
Design resolutions (path-exempt `/auth/*`; else require
`request.session.get('user')`, redirecting HTML-accepting requests to
`/auth/login/google` and 401-ing everything else; on success, decorate
`request.user`).
**Files:** `backend/src/auth/gate.ts`
**Standards:** none
**Depends on:** U2
**Acceptance check:** unit-testable in isolation with a mock
`FastifyRequest`/`reply` (no DB/browser) — covers: `/auth/*` passthrough,
no-session + `Accept: text/html` → redirect, no-session + JSON/no-`Accept` → 401,
valid session → `request.user` populated and the hook falls through.

### U6 — Wire it into `app.ts`
**Do:** Rewrite `buildApp()` (`backend/src/app.ts:13-21`): register session (U4)
→ register OAuth routes (U4) → `app.addHook('onRequest', authGate)` (U5) →
register the 3 existing route plugins unchanged
(`targetEnvironmentRoutes`/`runRoutes`/`dashboardRoutes`).
**Files:** `backend/src/app.ts`
**Standards:** none
**Depends on:** U4, U5
**Acceptance check:** `npm --prefix backend run typecheck` passes; `npm --prefix
backend run dev` still boots.

### U7 — Thread real identity into `triggerRun`
**Do:** Change `triggerRun(targetEnvironmentId: string, actor: AuthenticatedUser)`
in `backend/src/runs/service.ts:69-71` — replace the hardcoded `who: 'system'`
(line 109-114) with `who: actor.email`, drop the stub comment. Update
`backend/src/runs/routes.ts:11-28` to read `request.user` (guaranteed set — the
gate already ran on this non-`/auth/*` route) and pass it through; throw a
defensive internal error if somehow absent (unreachable in practice, not a real
auth gap).
**Files:** `backend/src/runs/service.ts`, `backend/src/runs/routes.ts`
**Standards:** none
**Depends on:** U2, U6
**Acceptance check:** triggering a run as an authenticated user produces a
`decision_log.who` equal to that user's email, not `'system'`.

### U8 — Update the e2e test
**Do:** In `backend/src/e2e/walkingSkeleton.test.ts`: add a `startFixtureIdp()` /
teardown pair mirroring `startFixtureTarget()` (lines 98-122). Add a login-dance
test helper that stitches the redirect chain by hand (the test plays "the
browser," since `app.inject()` never actually listens): (1) `app.inject(GET
/auth/login/google?login_hint=...)` → 302, capture `Location` (fixture-idp's
authorize URL) and the oauth2 plugin's state `Set-Cookie`; (2) a real `fetch()`
(fixture-idp is a real listening process) to that `Location` with `redirect:
'manual'` → 302 back to the callback URL, parse `code`/`state` off its `Location`
without following it; (3) `app.inject(GET
/auth/callback/google?code=...&state=...)`, forwarding step 1's `Set-Cookie` as
the `Cookie` header → capture the new session `Set-Cookie`. Use this helper to
carry a session cookie on the existing register/run tests. Replace the
`who === 'system'` assertion (line 295) with an assertion against the logged-in
fixture email. Add new cases: unauthenticated `GET /findings` and unauthenticated
`POST /target-environments/:id/runs` → denied (401/redirect), no state mutated;
`login_hint=mallory@gmail.com` → login rejected (403), no session cookie issued,
and a follow-up request with no cookie is still denied.
**Files:** `backend/src/e2e/walkingSkeleton.test.ts`
**Standards:** none
**Depends on:** U3, U6, U7
**Acceptance check:** `npm --prefix backend run test:e2e` passes, covering login
redirect, code exchange, userinfo fetch, session cookie set, authenticated
success, unauthenticated denial, and domain-restriction denial in one pass.

### U9 — README
**Do:** Replace the "Note on decision-log authorship" section
(`backend/README.md:133-138`) with a real "Authentication" section: the new env
vars and what each is for, `openssl rand -hex 32` for `SESSION_SECRET`, steps to
register a real Google OAuth client (Cloud Console: OAuth consent screen + Web
application credential, authorized redirect URI
`http://localhost:3000/auth/callback/google`), and a local-dev path via
`fixture-idp` that needs no real Google account (start it, set the
`GOOGLE_OAUTH_*`/`GOOGLE_USERINFO_URL` overrides, hit
`/auth/login/google?login_hint=alice@example-org.com` directly). Update the
existing walkthrough's `curl` examples (around lines 120-131) to show the login
step first.
**Files:** `backend/README.md`
**Standards:** none
**Depends on:** U4
**Acceptance check:** a fresh reader can follow it start-to-finish locally using
only `fixture-idp` (no real Google account needed) and reach an authenticated
`/findings` request.

## Flow chart (runtime auth flow)

```mermaid
flowchart TD
    A[Browser: GET /findings, no session] --> B{Auth gate hook}
    B -->|no session, Accept: html| C[302 -> /auth/login/google]
    C --> D[fastify/oauth2: redirect to Google\nor fixture-idp authorize]
    D --> E[User approves / fixture picks identity]
    E --> F[302 back to /auth/callback/google?code&state]
    F --> G[Exchange code for access_token\nvia Google/fixture-idp token endpoint]
    G --> H[fetch userinfo: email, email_verified, name]
    H --> I{email domain allowed\nand email_verified?}
    I -->|no| J[403, no session cookie set]
    I -->|yes| K[secure-session cookie set: user=email,name]
    K --> L[302 -> /]
    L --> M[Browser retries GET /findings\nwith session cookie]
    M --> B
    B -->|valid session| N[request.user set, handler runs]
    N --> O[GET /findings dashboard renders]

    P[POST /target-environments/:id/runs\nwith session cookie] --> B
    B -->|valid session| Q[triggerRun targetEnvironmentId, actor]
    Q --> R[Insert decision_log row:\nwho = actor.email]
```

**View this visually:** install the VS Code extension **Markdown Preview Mermaid
Support** (`bierner.markdown-mermaid`) and open this file in VS Code's built-in
Markdown preview (Ctrl+Shift+V / Cmd+Shift+V) to render the diagram inline.

## Verification

- Per-unit acceptance checks above (U1–U9), run in dependency order:
  U1 → U2 → U3 (parallel with U1/U2) → U4 → U5 (parallel with U4) → U6 → U7 → U8
  → U9.
- `npm --prefix backend run typecheck` and `npm --prefix backend test` (unit,
  including U5's isolated gate-hook test) clean at every checkpoint from U2
  onward.
- `npm --prefix backend run test:e2e` (U8) as the end-to-end proof, covering every
  Jira AC bullet in one pass: OAuth login works; no local user/roles table exists;
  every post-login decision-log entry carries the real identity; the walking
  skeleton's stub is gone; unauthenticated access is denied everywhere, not just
  the dashboard.
- Manual walkthrough via the updated `backend/README.md`, using `fixture-idp` (no
  real Google account required).

## Risks & gotchas

- **Domain check is a heuristic, not Google's authoritative signal.** Matching
  `email`'s suffix against `ALLOWED_GOOGLE_DOMAIN` (rather than decoding and
  verifying the ID token's `hd` claim) is right-sized here since the userinfo
  response comes straight from Google over TLS in response to a token Sentry
  itself just received from Google's token endpoint — there's no client-supplied
  credential to spoof. It would be wrong for an org using email aliasing across
  multiple domains; revisit if that ever applies.
- **No rate limiting or lockout on the login/callback routes.** Out of scope for
  an attribution-only, single-small-team internal tool, but worth a note if
  Sentry's dashboard is ever exposed beyond a trusted network.
- **Sessions are stateless cookies, so they can't be revoked** — logout only
  deletes the client's copy, and offboarding a user doesn't invalidate a cookie
  they already hold (short of rotating `SESSION_SECRET`, which logs everyone
  out). Mitigation (added in review): each session carries an `issuedAt`
  timestamp and the auth gate rejects sessions older than 7 days
  (`SESSION_MAX_AGE_MS` in `src/auth/gate.ts`), bounding the exposure window of
  a stolen or lingering cookie. The cookie itself remains a browser-session
  cookie (no `maxAge`), so it still dies with browser close client-side.
- **Real Google OAuth client registration and production `PUBLIC_BASE_URL` are
  ops/deployment decisions outside this repo's scope** — this plan makes them
  required env vars (same treatment as `target_environments.auth_material`) but
  doesn't itself register anything with Google Cloud.
- **`who` is stored as a bare email string**, not `"Name <email>"` or a JSON
  blob — fits the existing `decision_log.who TEXT NOT NULL` column with no schema
  change, and an email alone is already a real, traceable identity. Revisit only
  if a richer `who` shape is wanted later (would touch this plan's U7 and any
  future decision-log reader).

## Open questions / decisions

**Blocking:** none.

**Deferred:**
- `ALLOWED_GOOGLE_DOMAIN`'s real value, the real Google Cloud OAuth client
  registration, and the production `PUBLIC_BASE_URL` are all operator-supplied
  deployment config (same as `target_environments.auth_material`) — not needed to
  implement or test this story, only to actually deploy it.
- Session lifetime / idle timeout: no fixed value requested by the ticket;
  resolved in review to a 7-day server-enforced cap on a browser-session
  cookie (see Risks).
- `who` format (bare email vs. `"Name <email>"` vs. structured): resolved to
  bare email for this story; a one-line change in U7 if a richer shape is wanted
  later.
