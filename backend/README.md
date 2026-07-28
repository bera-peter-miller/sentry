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

## 4. Start the backend

In another terminal:

```
npm run dev
```

Listens on port 3000 by default (override with `PORT`).

## 5. Walkthrough: exercising both acceptance scenarios

With the DB migrated, the fixture target running on 4001, and the backend
running on 3000, the following `curl` commands walk through both the
"clean" (no regression) and "broken" (regression detected) scenarios.

### Register a TargetEnvironment pointing at the fixture target in clean mode

```
curl -X POST http://localhost:3000/target-environments \
  -H 'Content-Type: application/json' \
  -d '{"baseUrl":"http://localhost:4001/?mode=clean","authMaterial":"none","serviceName":"fixture-clean"}'
```

Response (capture the `id`):

```json
{"id":"778ef54e-50eb-4537-ab03-a159676515c3","baseUrl":"http://localhost:4001/?mode=clean","authMaterial":"[redacted]","serviceName":"fixture-clean","createdAt":"2026-07-28T17:09:31.002Z"}
```

### Trigger a run against it

```
curl -X POST http://localhost:3000/target-environments/<id>/runs
```

Response — no `finding`:

```json
{"run":{"id":"a10d46e6-a6bc-4896-9e5b-06550def5211","targetEnvironmentId":"778ef54e-50eb-4537-ab03-a159676515c3","startedAt":"2026-07-28T17:09:36.340Z","outcome":"clean"},"finding":null}
```

### Register a second TargetEnvironment pointing at broken mode

```
curl -X POST http://localhost:3000/target-environments \
  -H 'Content-Type: application/json' \
  -d '{"baseUrl":"http://localhost:4001/?mode=broken","authMaterial":"none","serviceName":"fixture-broken"}'
```

Response (capture the `id`):

```json
{"id":"939d0f91-9a09-406a-b906-39be16a672b9","baseUrl":"http://localhost:4001/?mode=broken","authMaterial":"[redacted]","serviceName":"fixture-broken","createdAt":"2026-07-28T17:09:41.822Z"}
```

### Trigger a run against it

```
curl -X POST http://localhost:3000/target-environments/<id>/runs
```

Response — a `finding` is present:

```json
{"run":{"id":"c839ef23-147e-4bb3-acc1-1ca485302892","targetEnvironmentId":"939d0f91-9a09-406a-b906-39be16a672b9","startedAt":"2026-07-28T17:09:50.557Z","outcome":"violation"},"finding":{"id":"119a6246-2eac-4f86-aeff-30cfe24f3b5a","shape":"baseline","tier":"structural","service":"fixture-broken","attributionRefs":{"runId":"c839ef23-147e-4bb3-acc1-1ca485302892","synthesisSource":"hardcoded-fixture-v1","targetEnvironmentId":"939d0f91-9a09-406a-b906-39be16a672b9"},"createdAt":"2026-07-28T17:09:50.560Z"}}
```

### View the dashboard

```
curl http://localhost:3000/findings
```

(or open `http://localhost:3000/findings` in a browser). The broken-mode
finding (`service: fixture-broken`) appears in the table; the clean-mode run
above produced no finding and so contributes no row.

## Note on decision-log authorship

Every state change (target-environment registration, run trigger, finding
creation, etc.) is recorded as an append-only decision-log entry. Until
SWO-4457 adds real authentication, the `who` field on every decision-log
entry is a stubbed `"system"` value.
