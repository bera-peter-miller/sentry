import type { FastifyInstance } from 'fastify';
import fastifyOauth2 from '@fastify/oauth2';

import type { AuthenticatedUser } from '../types.js';

/**
 * Registers Google OAuth2 login. Host URLs are env-overridable
 * (GOOGLE_OAUTH_AUTHORIZE_HOST / GOOGLE_OAUTH_TOKEN_HOST /
 * GOOGLE_USERINFO_URL) so tests/CI point at `fixture-idp` instead of real
 * Google; production defaults to Google's real endpoints.
 *
 * Domain restriction: any Google account can complete OAuth, but only an
 * `email_verified` account on `ALLOWED_GOOGLE_DOMAIN` is granted a session —
 * checked against the userinfo response fetched directly from Google (or
 * fixture-idp) over the access token Sentry itself just received from the
 * token endpoint, not a client-supplied credential. See the plan's Risks
 * section for why this is an accepted simplification over verifying the ID
 * token's `hd` claim.
 */

interface GoogleUserinfoResponse {
  email?: string;
  email_verified?: boolean;
  name?: string;
}

function requiredEnv(name: string): string {
  const value = process.env[name];
  if (!value) {
    throw new Error(`${name} env var is required`);
  }
  return value;
}

// Mirrors @fastify/oauth2's own `GOOGLE_CONFIGURATION` constant (its type
// declarations don't expose that static on the plugin's `export =` value,
// so it's restated here rather than cast around).
const GOOGLE_AUTH_CONFIG = {
  authorizeHost: 'https://accounts.google.com',
  authorizePath: '/o/oauth2/v2/auth',
  tokenHost: 'https://www.googleapis.com',
  tokenPath: '/oauth2/v4/token',
};

export function registerGoogleOAuth(app: FastifyInstance): void {
  const publicBaseUrl = process.env.PUBLIC_BASE_URL ?? `http://localhost:${process.env.PORT ?? 3000}`;
  const allowedDomain = requiredEnv('ALLOWED_GOOGLE_DOMAIN').toLowerCase();
  const userinfoUrl = process.env.GOOGLE_USERINFO_URL ?? 'https://www.googleapis.com/oauth2/v2/userinfo';

  // The fixture-idp overrides swap the entire identity provider out for a
  // test double that hands out any identity asked of it — never a valid
  // production configuration. Refuse outright rather than trusting whatever
  // the deploy environment happens to contain, and log loudly in every
  // other environment so a fixture-backed instance can't be mistaken for a
  // real one.
  const idpOverrides = ['GOOGLE_OAUTH_AUTHORIZE_HOST', 'GOOGLE_OAUTH_TOKEN_HOST', 'GOOGLE_USERINFO_URL'].filter(
    (name) => process.env[name],
  );
  if (idpOverrides.length > 0) {
    if (process.env.NODE_ENV === 'production') {
      throw new Error(
        `refusing to start: NODE_ENV=production but auth is pointed at a non-Google IdP via ${idpOverrides.join(', ')}`,
      );
    }
    app.log.warn({ idpOverrides }, 'AUTH IS RUNNING AGAINST A FIXTURE IDP — not real Google (dev/test only)');
  }

  // Not registering @fastify/cookie explicitly here: @fastify/secure-session
  // (registered before this, in app.ts) already registers it internally,
  // and @fastify/oauth2 guards its own internal registration with
  // `hasReplyDecorator('cookie')` — registering the raw plugin a second
  // time ourselves throws FST_ERR_DEC_ALREADY_PRESENT, since @fastify/cookie
  // itself doesn't guard against being loaded twice.
  app.register(fastifyOauth2, {
    name: 'googleOAuth2',
    scope: ['email', 'profile'],
    credentials: {
      client: {
        id: requiredEnv('GOOGLE_CLIENT_ID'),
        secret: requiredEnv('GOOGLE_CLIENT_SECRET'),
      },
      auth: {
        ...GOOGLE_AUTH_CONFIG,
        ...(process.env.GOOGLE_OAUTH_AUTHORIZE_HOST
          ? { authorizeHost: process.env.GOOGLE_OAUTH_AUTHORIZE_HOST }
          : {}),
        ...(process.env.GOOGLE_OAUTH_TOKEN_HOST ? { tokenHost: process.env.GOOGLE_OAUTH_TOKEN_HOST } : {}),
      },
    },
    callbackUri: `${publicBaseUrl}/auth/callback/google`,
    // Without an explicit path, the plugin's redirect-state cookie defaults
    // to the *setting* request's path (`/auth/login`), so it would never be
    // sent back on a request to the sibling path `/auth/callback/google` —
    // breaking the state check with "Invalid state". Pin it to `/` like the
    // session cookie (session.ts), and give it the same hardening — Lax is
    // safe here because the IdP's redirect back to the callback is a
    // top-level GET navigation, which Lax permits.
    cookie: {
      path: '/',
      httpOnly: true,
      sameSite: 'lax',
      secure: (process.env.PUBLIC_BASE_URL ?? '').startsWith('https:'),
    },
  });

  // Not using @fastify/oauth2's own `startRedirectPath` option: its built-in
  // redirect handler only forwards a fixed set of params (redirect_uri,
  // scope, state) to the provider's authorize URL, not arbitrary request
  // query params — so a `login_hint` on this request (a real Google feature
  // for pre-filling the account chooser, and how `fixture-idp`'s seeded
  // identities are selected in dev/test) would silently never reach the
  // provider. Building the URL via `generateAuthorizationUri` and adding
  // `login_hint` ourselves fixes that for both cases.
  app.get('/auth/login/google', async (request, reply) => {
    const { login_hint } = request.query as { login_hint?: string };
    const authorizationUri = await app.oauth2GoogleOAuth2!.generateAuthorizationUri(request, reply);
    if (login_hint) {
      const url = new URL(authorizationUri);
      url.searchParams.set('login_hint', login_hint);
      return reply.redirect(url.toString());
    }
    return reply.redirect(authorizationUri);
  });

  app.get('/auth/callback/google', async (request, reply) => {
    let accessToken: string;
    try {
      const { token } = await app.oauth2GoogleOAuth2!.getAccessTokenFromAuthorizationCodeFlow(request);
      accessToken = token.access_token;
    } catch (err) {
      // Expired/replayed code, mismatched or missing state cookie, IdP
      // rejection — all "this login attempt is dead, start over" cases, not
      // server faults. Don't 500 with plugin internals.
      request.log.warn({ err }, 'OAuth code exchange failed');
      return reply.status(400).send({ error: 'login failed — restart at /auth/login/google' });
    }

    const userinfoResponse = await fetch(userinfoUrl, {
      headers: { Authorization: `Bearer ${accessToken}` },
      // A stalled IdP shouldn't hang the callback for undici's long default.
      signal: AbortSignal.timeout(5000),
    });
    if (!userinfoResponse.ok) {
      return reply.status(502).send({ error: 'failed to fetch userinfo from identity provider' });
    }
    const userinfo = (await userinfoResponse.json()) as GoogleUserinfoResponse;

    // Google normalizes emails to lowercase already; lowercasing here keeps
    // the domain check and decision-log attribution casing-proof anyway.
    const email = userinfo.email?.toLowerCase();
    if (!email || !userinfo.email_verified || !email.endsWith(`@${allowedDomain}`)) {
      return reply.status(403).send({ error: 'account not permitted' });
    }

    const user: AuthenticatedUser = { email, name: userinfo.name ?? email };
    request.session.set('user', user);
    request.session.set('issuedAt', Date.now());
    return reply.redirect('/');
  });

  app.get('/auth/logout', async (request, reply) => {
    request.session.delete();
    return reply.redirect('/auth/login/google');
  });
}
