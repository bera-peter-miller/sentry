/**
 * End-to-end proof for SWO-4456 (the walking skeleton) and SWO-4457
 * (attribution-only auth): boots a real local Postgres + a fixture-target
 * child process + a fixture-idp child process, builds the real app via
 * `buildApp()`, and drives it entirely over HTTP (via Fastify's `.inject()`,
 * no listening port needed) plus direct DB reads for verification.
 *
 * Test names are written to read as a checklist against the Jira acceptance
 * criteria (see docs/plans/swo-4456-walking-skeleton.md and
 * docs/plans/swo-4457-attribution-only-auth.md) — every bullet has a
 * corresponding assertion below.
 *
 * The DB is shared with other manual verification, so every assertion here
 * either targets a delta (captured before/after this test's own actions) or
 * looks up rows by an id this test itself created — never "most recent row"
 * or an absolute count.
 *
 * Auth env vars (SESSION_SECRET, ALLOWED_GOOGLE_DOMAIN, GOOGLE_CLIENT_*, and
 * the GOOGLE_OAUTH_ and GOOGLE_USERINFO_URL fixture-idp overrides) are set
 * below, before `buildApp()` is dynamically imported and called — a static
 * top-level `import { buildApp } from '../app.js'` would evaluate before
 * this file's own body runs (ESM import hoisting), too early for `buildApp`
 * to see these env vars.
 */
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { execFile, spawn, type ChildProcess } from 'node:child_process';
import { promisify } from 'node:util';
import type { FastifyInstance } from 'fastify';

import { getPool } from '../db/pool.js';
import type { AuthenticatedUser, Finding, Run, TargetEnvironment } from '../types.js';

const execFileAsync = promisify(execFile);

const FIXTURE_TARGET_PORT = 4099;
const FIXTURE_TARGET_URL = `http://localhost:${FIXTURE_TARGET_PORT}`;

const FIXTURE_IDP_PORT = 4097;
const FIXTURE_IDP_URL = `http://localhost:${FIXTURE_IDP_PORT}`;

const CLEAN_AUTH_MATERIAL = 'e2e-verification-secret-clean-do-not-leak';
const BROKEN_AUTH_MATERIAL = 'e2e-verification-secret-broken-do-not-leak';

const IN_DOMAIN_IDENTITY: AuthenticatedUser = { email: 'alice@example-org.com', name: 'Alice (in-domain)' };
const OUT_OF_DOMAIN_LOGIN_HINT = 'mallory@gmail.com';

process.env.SESSION_SECRET ??= '0'.repeat(64); // 32-byte hex; test-only, not a real secret.
process.env.ALLOWED_GOOGLE_DOMAIN ??= 'example-org.com';
process.env.GOOGLE_CLIENT_ID ??= 'e2e-test-client-id';
process.env.GOOGLE_CLIENT_SECRET ??= 'e2e-test-client-secret';
process.env.PUBLIC_BASE_URL ??= 'http://localhost:3000';
process.env.GOOGLE_OAUTH_AUTHORIZE_HOST ??= FIXTURE_IDP_URL;
process.env.GOOGLE_OAUTH_TOKEN_HOST ??= FIXTURE_IDP_URL;
process.env.GOOGLE_USERINFO_URL ??= `${FIXTURE_IDP_URL}/oauth2/v2/userinfo`;

const { buildApp } = await import('../app.js');

let fixtureTargetProcess: ChildProcess | undefined;
let fixtureIdpProcess: ChildProcess | undefined;
const app: FastifyInstance = buildApp();

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Extracts just the `name=value` pairs from one or more `Set-Cookie` headers, joined for a `Cookie` request header. */
function cookieHeaderFromSetCookie(setCookie: string | string[] | undefined): string {
  const values = setCookie === undefined ? [] : Array.isArray(setCookie) ? setCookie : [setCookie];
  return values.map((value) => value.split(';')[0]).join('; ');
}

/**
 * Drives the full OAuth login dance against fixture-idp and returns the
 * outcome — the test plays "the browser," since `app.inject()` never
 * actually listens:
 *
 *  1. `app.inject(GET /auth/login/google)` against our own app -> 302,
 *     capturing the fixture-idp authorize URL and the oauth2 plugin's
 *     redirect-state `Set-Cookie`.
 *  2. A real `fetch()` to that authorize URL (fixture-idp is a real
 *     listening process, unlike `app`) with `redirect: 'manual'` -> 302 back
 *     to our callback URL; `login_hint` is forwarded onto the IdP's
 *     authorize URL by our own `/auth/login/google` route (standing in for
 *     what a real user would pick in Google's account chooser).
 *  3. `app.inject(GET /auth/callback/google)`, forwarding step 1's session
 *     state cookie, to complete the flow.
 */
async function loginAs(
  loginHint: string,
): Promise<{ status: number; cookie?: string }> {
  const startResponse = await app.inject({
    method: 'GET',
    url: `/auth/login/google?login_hint=${encodeURIComponent(loginHint)}`,
  });
  assert.equal(startResponse.statusCode, 302, 'login-start should redirect to the IdP');
  const stateCookie = cookieHeaderFromSetCookie(startResponse.headers['set-cookie']);

  const authorizeUrl = new URL(startResponse.headers.location as string);
  assert.equal(authorizeUrl.searchParams.get('login_hint'), loginHint, 'login_hint must reach the IdP');
  const idpResponse = await fetch(authorizeUrl.toString(), { redirect: 'manual' });
  assert.equal(idpResponse.status, 302, 'fixture-idp authorize should redirect back to our callback');
  const callbackLocation = new URL(idpResponse.headers.get('location')!);

  const callbackResponse = await app.inject({
    method: 'GET',
    url: `/auth/callback/google?${callbackLocation.searchParams.toString()}`,
    headers: { cookie: stateCookie },
  });

  if (callbackResponse.statusCode === 403) {
    return { status: 403 };
  }

  assert.equal(callbackResponse.statusCode, 302, 'successful login should redirect to /');
  return { status: 302, cookie: cookieHeaderFromSetCookie(callbackResponse.headers['set-cookie']) };
}

/**
 * Ensures the `sentry-postgres` Docker container is up, waits for it to
 * accept connections, and applies migrations only if the schema isn't
 * already present — never blindly re-creates the container or re-runs
 * migrations when things are already fine.
 */
async function ensurePostgresReady(): Promise<void> {
  try {
    const { stdout } = await execFileAsync('docker', [
      'inspect',
      '-f',
      '{{.State.Running}}',
      'sentry-postgres',
    ]);
    if (stdout.trim() !== 'true') {
      await execFileAsync('docker', ['start', 'sentry-postgres']);
    }
  } catch {
    // Container doesn't exist yet in this environment — create it exactly
    // as documented for local dev.
    await execFileAsync('docker', [
      'run',
      '-d',
      '--name',
      'sentry-postgres',
      '-e',
      'POSTGRES_USER=sentry',
      '-e',
      'POSTGRES_PASSWORD=sentry',
      '-e',
      'POSTGRES_DB=sentry',
      '-p',
      '5433:5432',
      'postgres:16',
    ]);
  }

  const connectDeadline = Date.now() + 30_000;
  let connected = false;
  while (Date.now() < connectDeadline) {
    try {
      await getPool().query('SELECT 1');
      connected = true;
      break;
    } catch {
      await sleep(500);
    }
  }
  assert.ok(connected, 'sentry-postgres did not become reachable within 30s');

  const { rows } = await getPool().query<{ to_regclass: string | null }>(
    "SELECT to_regclass('public.findings') AS to_regclass",
  );
  if (rows[0]?.to_regclass === null) {
    await execFileAsync('npx', ['tsx', 'src/db/migrate.ts']);
  }
}

/** Starts the fixture-target server as a child process and waits until it answers HTTP. */
async function startFixtureTarget(): Promise<void> {
  // `detached: true` makes this child the leader of its own process group,
  // so teardown can kill the *group* (tsx itself forks a loader child
  // process — killing only the immediate `npx`/`tsx` pid leaves that
  // grandchild running and the port held open).
  fixtureTargetProcess = spawn('npx', ['tsx', 'fixture-target/server.ts'], {
    env: { ...process.env, FIXTURE_TARGET_PORT: String(FIXTURE_TARGET_PORT) },
    stdio: 'ignore',
    detached: true,
  });

  const readyDeadline = Date.now() + 30_000;
  while (Date.now() < readyDeadline) {
    try {
      const response = await fetch(`${FIXTURE_TARGET_URL}/?mode=clean`);
      if (response.ok) {
        return;
      }
    } catch {
      // not up yet
    }
    await sleep(300);
  }
  throw new Error('fixture-target server did not become ready within 30s');
}

/** Starts the fixture-idp server as a child process and waits until it answers HTTP. */
async function startFixtureIdp(): Promise<void> {
  fixtureIdpProcess = spawn('npx', ['tsx', 'fixture-idp/server.ts'], {
    env: { ...process.env, FIXTURE_IDP_PORT: String(FIXTURE_IDP_PORT) },
    stdio: 'ignore',
    detached: true,
  });

  const readyDeadline = Date.now() + 30_000;
  while (Date.now() < readyDeadline) {
    try {
      // Any HTTP response (even a 401 for a bogus token) means the server
      // is up and routing — there's no unauthenticated health endpoint.
      await fetch(`${FIXTURE_IDP_URL}/oauth2/v2/userinfo`, {
        headers: { Authorization: 'Bearer readiness-probe' },
      });
      return;
    } catch {
      // not up yet
    }
    await sleep(300);
  }
  throw new Error('fixture-idp server did not become ready within 30s');
}

before(async () => {
  await ensurePostgresReady();
  await startFixtureTarget();
  await startFixtureIdp();
});

after(async () => {
  if (fixtureTargetProcess?.pid) {
    // Kill the whole process group (negative pid) so tsx's own loader
    // child process is reaped too, not just the immediate npx/tsx pid.
    try {
      process.kill(-fixtureTargetProcess.pid, 'SIGKILL');
    } catch {
      // already exited
    }
  }
  if (fixtureIdpProcess?.pid) {
    try {
      process.kill(-fixtureIdpProcess.pid, 'SIGKILL');
    } catch {
      // already exited
    }
  }
  await app.close();
  await getPool().end();
});

// ---------------------------------------------------------------------------
// Authentication scenario (SWO-4457): AC "OAuth login works", "every
// post-login decision-log entry carries the real identity", "unauthenticated
// access is denied everywhere, not just the dashboard", domain restriction.
// ---------------------------------------------------------------------------

let sessionCookie: string;

test('unauthenticated access is denied on both the dashboard and the run-trigger route, with no state mutated', async () => {
  const dashboardResponse = await app.inject({ method: 'GET', url: '/findings' });
  assert.equal(dashboardResponse.statusCode, 401);
  assert.equal(dashboardResponse.json<{ error: string }>().error, 'authentication required');

  // The auth gate runs before route logic, so this 401s regardless of
  // whether the id resolves to a real target environment.
  const runResponse = await app.inject({
    method: 'POST',
    url: '/target-environments/00000000-0000-0000-0000-000000000000/runs',
  });
  assert.equal(runResponse.statusCode, 401);
});

test('a browser-facing unauthenticated request is redirected to the login flow instead of 401ed', async () => {
  const response = await app.inject({
    method: 'GET',
    url: '/findings',
    headers: { accept: 'text/html' },
  });
  assert.equal(response.statusCode, 302);
  assert.equal(response.headers.location, '/auth/login/google');
});

test('login is rejected for an out-of-domain account: 403, no session cookie issued, and a follow-up request with no cookie is still denied', async () => {
  const result = await loginAs(OUT_OF_DOMAIN_LOGIN_HINT);
  assert.equal(result.status, 403, 'mallory@gmail.com is outside ALLOWED_GOOGLE_DOMAIN');
  assert.equal(result.cookie, undefined, 'no session cookie should be issued on a rejected login');

  const response = await app.inject({ method: 'GET', url: '/findings' });
  assert.equal(response.statusCode, 401, 'no cookie was carried over, so this is still unauthenticated');
});

test('operator can log in via Google OAuth (via fixture-idp) and reach the login-gated dashboard', async () => {
  const result = await loginAs(IN_DOMAIN_IDENTITY.email);
  assert.equal(result.status, 302, 'alice@example-org.com is on ALLOWED_GOOGLE_DOMAIN');
  assert.ok(result.cookie, 'a session cookie must be issued on a successful login');
  sessionCookie = result.cookie!;

  const response = await app.inject({
    method: 'GET',
    url: '/findings',
    headers: { cookie: sessionCookie },
  });
  assert.equal(response.statusCode, 200, 'the session cookie grants access to the login-gated dashboard');
});

// ---------------------------------------------------------------------------
// Clean-run scenario: AC "operator can register a TargetEnvironment", "fixture
// Playwright session runs against it", "a clean run produces no finding".
// ---------------------------------------------------------------------------

let cleanTargetEnvironmentId: string;

test('operator can register a TargetEnvironment (auth material redacted in the response)', async () => {
  const response = await app.inject({
    method: 'POST',
    url: '/target-environments',
    headers: { cookie: sessionCookie },
    payload: {
      baseUrl: `${FIXTURE_TARGET_URL}/?mode=clean`,
      authMaterial: CLEAN_AUTH_MATERIAL,
      serviceName: 'e2e-verification-clean',
    },
  });

  assert.equal(response.statusCode, 201);
  const body = response.json<TargetEnvironment>();
  assert.ok(body.id, 'expected a generated id');
  assert.equal(body.serviceName, 'e2e-verification-clean');
  assert.notEqual(body.authMaterial, CLEAN_AUTH_MATERIAL);
  assert.ok(
    !JSON.stringify(body).includes(CLEAN_AUTH_MATERIAL),
    'response body must not contain the real auth material anywhere',
  );

  cleanTargetEnvironmentId = body.id;
});

test('a fixture Playwright session runs against the registered TargetEnvironment and a clean run produces no finding', async () => {
  const beforeRuns = await getPool().query(
    'SELECT id FROM runs WHERE target_environment_id = $1',
    [cleanTargetEnvironmentId],
  );
  assert.equal(beforeRuns.rowCount, 0, 'no runs should exist yet for this fresh target environment');

  const response = await app.inject({
    method: 'POST',
    url: `/target-environments/${cleanTargetEnvironmentId}/runs`,
    headers: { cookie: sessionCookie },
  });

  assert.equal(response.statusCode, 201);
  const body = response.json<{ run: Run; finding: Finding | null }>();
  assert.equal(body.finding, null, 'a clean run must not produce a finding');
  assert.equal(body.run.targetEnvironmentId, cleanTargetEnvironmentId);
  assert.equal(body.run.outcome, 'clean');

  const runRows = await getPool().query<{ id: string; outcome: string }>(
    'SELECT id, outcome FROM runs WHERE target_environment_id = $1',
    [cleanTargetEnvironmentId],
  );
  assert.equal(runRows.rowCount, 1, 'exactly one run row for this target environment');
  assert.equal(runRows.rows[0]?.outcome, 'clean');
  assert.equal(runRows.rows[0]?.id, body.run.id);

  const findingRows = await getPool().query(
    "SELECT id FROM findings WHERE attribution_refs->>'targetEnvironmentId' = $1",
    [cleanTargetEnvironmentId],
  );
  assert.equal(findingRows.rowCount, 0, 'zero findings reference this clean target environment');

  const decisionLogRows = await getPool().query(
    "SELECT id FROM decision_log WHERE new_state->>'id' IN (SELECT id FROM findings WHERE attribution_refs->>'targetEnvironmentId' = $1)",
    [cleanTargetEnvironmentId],
  );
  assert.equal(decisionLogRows.rowCount, 0, 'zero decision_log rows reference this clean target environment');
});

// ---------------------------------------------------------------------------
// Violation-run scenario: AC "baseline check evaluates every run", "a
// violation emits a classified Finding", "finding appears on dashboard",
// "Finding creation is an append-only decision-log entry ... replayable to
// current state", "who is a stubbed identity".
// ---------------------------------------------------------------------------

let brokenTargetEnvironmentId: string;
let brokenFindingId: string;
let brokenRunId: string;

test('operator can register a second TargetEnvironment pointed at the broken fixture mode', async () => {
  const response = await app.inject({
    method: 'POST',
    url: '/target-environments',
    headers: { cookie: sessionCookie },
    payload: {
      baseUrl: `${FIXTURE_TARGET_URL}/?mode=broken`,
      authMaterial: BROKEN_AUTH_MATERIAL,
      serviceName: 'e2e-verification-broken',
    },
  });

  assert.equal(response.statusCode, 201);
  const body = response.json<TargetEnvironment>();
  assert.notEqual(body.authMaterial, BROKEN_AUTH_MATERIAL);
  assert.ok(!JSON.stringify(body).includes(BROKEN_AUTH_MATERIAL));

  brokenTargetEnvironmentId = body.id;
});

test('baseline check evaluates the run with no authoring step and a violation emits a fully classified Finding (shape=baseline, tier=structural, service, attribution refs)', async () => {
  const response = await app.inject({
    method: 'POST',
    url: `/target-environments/${brokenTargetEnvironmentId}/runs`,
    headers: { cookie: sessionCookie },
  });

  assert.equal(response.statusCode, 201);
  const body = response.json<{ run: Run; finding: Finding | null }>();
  assert.equal(body.run.outcome, 'violation');
  assert.ok(body.finding, 'a violation run must produce a finding');

  const finding = body.finding as Finding;
  assert.equal(finding.shape, 'baseline');
  assert.equal(finding.tier, 'structural');
  assert.equal(finding.service, 'e2e-verification-broken');
  assert.equal(finding.attributionRefs.runId, body.run.id);
  assert.equal(finding.attributionRefs.targetEnvironmentId, brokenTargetEnvironmentId);
  assert.equal(finding.attributionRefs.synthesisSource, 'hardcoded-fixture-v1');
  // versionSha is part of the classification's shape, but legitimately
  // absent here (and dropped entirely by JSON serialization, since it's
  // `undefined`) because this target environment has no `versionEndpoint`
  // configured — resolveVersionSha falls back to "no version available".
  assert.equal(finding.versionSha, undefined);

  brokenFindingId = finding.id;
  brokenRunId = body.run.id;

  const runRows = await getPool().query<{ id: string; outcome: string }>(
    'SELECT id, outcome FROM runs WHERE target_environment_id = $1',
    [brokenTargetEnvironmentId],
  );
  assert.equal(runRows.rowCount, 1, 'exactly one run row for this target environment');
  assert.equal(runRows.rows[0]?.outcome, 'violation');
});

test('Finding creation is an append-only decision-log entry with who/when/action/reason/prior-state, and who is the real logged-in identity', async () => {
  const { rows } = await getPool().query<{
    id: string;
    finding_id: string;
    who: string;
    when: Date | string;
    action: string;
    reason: string;
    prior_state: unknown;
    new_state: { id: string; shape: string; tier: string; service: string };
  }>('SELECT * FROM decision_log WHERE finding_id = $1', [brokenFindingId]);

  assert.equal(rows.length, 1, 'exactly one decision_log entry for this finding');
  const entry = rows[0]!;

  assert.equal(entry.finding_id, brokenFindingId);
  assert.equal(entry.who, IN_DOMAIN_IDENTITY.email, 'who is the real logged-in identity, not the old system stub');
  assert.ok(entry.when, 'when is populated');
  assert.equal(entry.action, 'finding_created');
  assert.ok(entry.reason.length > 0, 'reason is populated');
  assert.equal(entry.prior_state, null, 'a freshly created finding has no prior state');

  // Replayable to current state: new_state carries the same finding's
  // content, not just a bare reference.
  assert.equal(entry.new_state.id, brokenFindingId);
  assert.equal(entry.new_state.shape, 'baseline');
  assert.equal(entry.new_state.tier, 'structural');
  assert.equal(entry.new_state.service, 'e2e-verification-broken');
});

test('the finding appears on the minimal dashboard list', async () => {
  const response = await app.inject({
    method: 'GET',
    url: '/findings',
    headers: { cookie: sessionCookie },
  });

  assert.equal(response.statusCode, 200);
  assert.match(response.headers['content-type'] as string, /text\/html/);
  assert.ok(response.body.includes(brokenFindingId), 'dashboard HTML contains the finding id');
  assert.ok(
    response.body.includes('e2e-verification-broken'),
    'dashboard HTML contains the broken service name',
  );
  assert.ok(response.body.includes(brokenRunId), 'dashboard HTML contains the attributed run id');
});
