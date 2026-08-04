# Sentry backend

Session-based regression-testing platform for the Rocket (backend) + Launchpad
(frontend) pair. This is the walking-skeleton backend: target-environment
registration, run triggering, the always-on baseline oracle, and a read-only
findings dashboard.

## Prerequisites

- Node >= 18
- Docker
- npm

## 1. Start the database

The backend expects a Postgres instance reachable at
`postgres://sentry:sentry@localhost:5433/sentry` (overridable via the
`DATABASE_URL` env var).

Check whether it's already running:

```
docker ps --filter name=sentry-postgres
```

If you don't see a `sentry-postgres` container, create one:

```
docker run -d --name sentry-postgres \
  -e POSTGRES_USER=sentry -e POSTGRES_PASSWORD=sentry -e POSTGRES_DB=sentry \
  -p 5433:5432 postgres:16
```

If a `sentry-postgres` container is already running, just reuse it — no need
to create a second one.

## 2. Run migrations

```
npm run migrate
```

## 3. Start the fixture target

The fixture target is a tiny standalone test-double app (not part of Sentry
itself) that stands in for Rocket + Launchpad during local dev/testing. Run
it in its own terminal (or background it):

```
npm run fixture-target
```

It listens on port 4001 by default (override with `FIXTURE_TARGET_PORT`).

## 4. Set up authentication

Every route requires a login (SWO-4457: attribution-only auth — there are no
roles, login exists solely so `decision_log.who` is a real, traceable
identity). Set these env vars before starting the backend:

| Env var | Purpose |
| --- | --- |
| `SESSION_SECRET` | 32-byte hex key for the session cookie. Generate with `openssl rand -hex 32`. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Your Google OAuth client's credentials. |
| `ALLOWED_GOOGLE_DOMAIN` | Only `email_verified` accounts on this Workspace domain (e.g. `your-org.com`) are granted a session. |
| `PUBLIC_BASE_URL` | Defaults to `http://localhost:${PORT}` (i.e. `http://localhost:3000`). |
| `GOOGLE_OAUTH_AUTHORIZE_HOST` / `GOOGLE_OAUTH_TOKEN_HOST` / `GOOGLE_USERINFO_URL` | Test-mode overrides pointing at `fixture-idp` instead of real Google — see option B below. Leave unset for real Google. The backend refuses to start with any of these set when `NODE_ENV=production`, and logs a loud warning otherwise. |

Sessions are valid for 7 days from login, then re-login is required (the
session is a stateless cookie with no server-side store, so this cap is the
only server-enforced expiry — see `src/auth/gate.ts`).

### Option A: a real Google OAuth client

1. In Google Cloud Console: create an OAuth consent screen, then a **Web
   application** OAuth client.
2. Add `http://localhost:3000/auth/callback/google` as an authorized
   redirect URI.
3. Set `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET` from that client, and
   `ALLOWED_GOOGLE_DOMAIN` to your Workspace domain.

### Option B: `fixture-idp` (no real Google account needed)

`fixture-idp` is a standalone test double mimicking Google's OAuth +
userinfo endpoints, seeded with two fixture identities: an in-domain
`alice@example-org.com` and an out-of-domain `mallory@gmail.com` (to exercise
the domain restriction). Any other email-shaped `login_hint` is synthesized
on the fly, so you can impersonate an arbitrary identity for testing (e.g.
`login_hint=carol@example-org.com` to see decision-log entries attributed to
her). Start it in its own terminal:

```
npm run fixture-idp
```

It listens on `127.0.0.1:4098` by default (override with `FIXTURE_IDP_PORT`
/ `FIXTURE_IDP_HOST` — loopback-only on purpose: it hands out any identity
asked of it). Then
point the backend at it and use any placeholder client id/secret (fixture-idp
doesn't validate them):

```
export SESSION_SECRET=$(openssl rand -hex 32)
export ALLOWED_GOOGLE_DOMAIN=example-org.com
export GOOGLE_CLIENT_ID=local-dev
export GOOGLE_CLIENT_SECRET=local-dev
export GOOGLE_OAUTH_AUTHORIZE_HOST=http://localhost:4098
export GOOGLE_OAUTH_TOKEN_HOST=http://localhost:4098
export GOOGLE_USERINFO_URL=http://localhost:4098/oauth2/v2/userinfo
```

## 5. Start the backend

In another terminal (with the auth env vars above exported):

```
npm run dev
```

Listens on port 3000 by default (override with `PORT`).

## 6. Walkthrough: exercising both acceptance scenarios

With the DB migrated, the fixture target running on 4001, the backend
running on 3000 (auth env vars set per step 4), the following commands log
in and then walk through both the "clean" (no regression) and "broken"
(regression detected) scenarios.

### Log in

Using `fixture-idp` (option B above), a `login_hint` picks the fixture
identity — no browser needed, just a `curl` cookie jar following the
redirect chain:

```
curl -sL -c cookies.txt "http://localhost:3000/auth/login/google?login_hint=alice@example-org.com"
```

(The final hop lands on `/`, which 404s — there's no dashboard at the root
path, only `/findings` — that's expected; the cookie jar in `cookies.txt` now
holds a valid session either way.) Using a real Google client (option A),
open `http://localhost:3000/auth/login/google` in a browser instead and copy
the resulting session cookie for use with `curl -H "Cookie: ..."` below, or
just continue the walkthrough directly in the browser.

Every command below passes `-b cookies.txt` to carry that session.

### Register a TargetEnvironment pointing at the fixture target in clean mode

```
curl -b cookies.txt -X POST http://localhost:3000/target-environments \
  -H 'Content-Type: application/json' \
  -d '{"baseUrl":"http://localhost:4001/?mode=clean","authMaterial":"none","serviceName":"fixture-clean"}'
```

Response (capture the `id`):

```json
{"id":"778ef54e-50eb-4537-ab03-a159676515c3","baseUrl":"http://localhost:4001/?mode=clean","authMaterial":"[redacted]","serviceName":"fixture-clean","createdAt":"2026-07-28T17:09:31.002Z"}
```

### Trigger a run against it

```
curl -b cookies.txt -X POST http://localhost:3000/target-environments/<id>/runs
```

Response — no `finding`:

```json
{"run":{"id":"a10d46e6-a6bc-4896-9e5b-06550def5211","targetEnvironmentId":"778ef54e-50eb-4537-ab03-a159676515c3","startedAt":"2026-07-28T17:09:36.340Z","outcome":"clean"},"finding":null}
```

### Register a second TargetEnvironment pointing at broken mode

```
curl -b cookies.txt -X POST http://localhost:3000/target-environments \
  -H 'Content-Type: application/json' \
  -d '{"baseUrl":"http://localhost:4001/?mode=broken","authMaterial":"none","serviceName":"fixture-broken"}'
```

Response (capture the `id`):

```json
{"id":"939d0f91-9a09-406a-b906-39be16a672b9","baseUrl":"http://localhost:4001/?mode=broken","authMaterial":"[redacted]","serviceName":"fixture-broken","createdAt":"2026-07-28T17:09:41.822Z"}
```

### Trigger a run against it

```
curl -b cookies.txt -X POST http://localhost:3000/target-environments/<id>/runs
```

Response — a `finding` is present:

```json
{"run":{"id":"c839ef23-147e-4bb3-acc1-1ca485302892","targetEnvironmentId":"939d0f91-9a09-406a-b906-39be16a672b9","startedAt":"2026-07-28T17:09:50.557Z","outcome":"violation"},"finding":{"id":"119a6246-2eac-4f86-aeff-30cfe24f3b5a","shape":"baseline","tier":"structural","service":"fixture-broken","attributionRefs":{"runId":"c839ef23-147e-4bb3-acc1-1ca485302892","synthesisSource":"hardcoded-fixture-v1","targetEnvironmentId":"939d0f91-9a09-406a-b906-39be16a672b9"},"createdAt":"2026-07-28T17:09:50.560Z"}}
```

### View the dashboard

```
curl -b cookies.txt http://localhost:3000/findings
```

(or open `http://localhost:3000/findings` in a browser, logged in). The
broken-mode finding (`service: fixture-broken`) appears in the table; the
clean-mode run above produced no finding and so contributes no row.

## Authentication and decision-log attribution

Every state change (target-environment registration, run trigger, finding
creation, etc.) is recorded as an append-only decision-log entry. Since
SWO-4457, `who` on every decision-log entry is the real logged-in user's
email — the login step above is what makes that identity real instead of a
stubbed `"system"` value.

Logging out (clears the session cookie and redirects to the login flow):

```
curl -b cookies.txt http://localhost:3000/auth/logout
```
