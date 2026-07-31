import { randomBytes } from 'node:crypto';

import Fastify from 'fastify';

/**
 * Fixture IdP: a tiny fake stand-in for Google's OAuth2 + userinfo
 * endpoints, checked in purely as a local dev/test double so SWO-4457's
 * login flow (and the e2e test) can be exercised without a real Google
 * account. Mirrors fixture-target's approach: a separate standalone Fastify
 * app, driven by query params rather than real credentials.
 *
 * `@fastify/oauth2`'s host URLs and the userinfo URL are env-overridable
 * (GOOGLE_OAUTH_AUTHORIZE_HOST / GOOGLE_OAUTH_TOKEN_HOST /
 * GOOGLE_USERINFO_URL) to point at this fixture instead of real Google.
 *
 * Flow mirrors Google's three endpoints:
 *   - GET  /o/oauth2/v2/auth       (authorize)
 *   - POST /oauth2/v4/token        (token exchange)
 *   - GET  /oauth2/v2/userinfo     (identity lookup)
 *
 * `login_hint` picks which seeded fixture identity the flow logs in as, so
 * both the happy path (in-domain) and the domain-restriction rejection
 * (out-of-domain) can be exercised end-to-end.
 *
 * Fixed default port, overridable via FIXTURE_IDP_PORT.
 */

const DEFAULT_PORT = 4098;
const PORT = process.env.FIXTURE_IDP_PORT ? Number(process.env.FIXTURE_IDP_PORT) : DEFAULT_PORT;

interface FixtureIdentity {
  email: string;
  email_verified: boolean;
  name: string;
}

const FIXTURE_IDENTITIES: Record<string, FixtureIdentity> = {
  'alice@example-org.com': {
    email: 'alice@example-org.com',
    email_verified: true,
    name: 'Alice (in-domain)',
  },
  'mallory@gmail.com': {
    email: 'mallory@gmail.com',
    email_verified: true,
    name: 'Mallory (out-of-domain)',
  },
};

// Single-use authorization codes, minted at /authorize and consumed exactly
// once at /token. Not persisted anywhere — this process's lifetime is the
// whole of its usefulness.
const pendingCodes = new Map<string, string>();
// Access tokens minted at /token, looked up at /userinfo. No expiry tracked
// (expires_in is reported but not enforced) — this is a test double, not a
// security boundary.
const issuedTokens = new Map<string, string>();

function mintOpaqueToken(): string {
  return randomBytes(24).toString('hex');
}

const app = Fastify({ logger: true });

app.addContentTypeParser(
  'application/x-www-form-urlencoded',
  { parseAs: 'string' },
  (_request, body, done) => {
    try {
      done(null, new URLSearchParams(body as string));
    } catch (err) {
      done(err as Error, undefined);
    }
  },
);

app.get('/o/oauth2/v2/auth', async (request, reply) => {
  const { login_hint, redirect_uri, state } = request.query as {
    login_hint?: string;
    redirect_uri?: string;
    state?: string;
  };

  if (!redirect_uri) {
    reply.code(400).send({ error: 'missing redirect_uri' });
    return;
  }
  if (!login_hint || !(login_hint in FIXTURE_IDENTITIES)) {
    reply.code(400).send({ error: 'unknown login_hint fixture identity' });
    return;
  }

  const code = mintOpaqueToken();
  pendingCodes.set(code, login_hint);

  const location = new URL(redirect_uri);
  location.searchParams.set('code', code);
  if (state !== undefined) {
    location.searchParams.set('state', state);
  }
  reply.redirect(location.toString(), 302);
});

app.post('/oauth2/v4/token', async (request, reply) => {
  const params = request.body as URLSearchParams;
  const code = params.get('code');

  if (!code || !pendingCodes.has(code)) {
    reply.code(400).send({ error: 'invalid_grant' });
    return;
  }

  const email = pendingCodes.get(code)!;
  // Single-use: consumed on first exchange, matching a real authorization
  // code grant.
  pendingCodes.delete(code);

  const accessToken = mintOpaqueToken();
  issuedTokens.set(accessToken, email);

  reply.send({
    access_token: accessToken,
    token_type: 'bearer',
    expires_in: 3600,
  });
});

app.get('/oauth2/v2/userinfo', async (request, reply) => {
  const auth = request.headers.authorization;
  const token = auth?.startsWith('Bearer ') ? auth.slice('Bearer '.length) : undefined;

  if (!token || !issuedTokens.has(token)) {
    reply.code(401).send({ error: 'invalid_token' });
    return;
  }

  const email = issuedTokens.get(token)!;
  reply.send(FIXTURE_IDENTITIES[email]);
});

app.listen({ port: PORT, host: '0.0.0.0' }, (err) => {
  if (err) {
    app.log.error(err);
    process.exit(1);
  }
});
