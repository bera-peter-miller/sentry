import type { FastifyInstance } from 'fastify';
import fastifySecureSession from '@fastify/secure-session';

/**
 * Registers a stateless, cookie-carried session (no server-side session
 * store, no users table — matches "no local user management" literally).
 * The cookie holds `{ email, name }` directly, set once at OAuth callback
 * time (see `googleOAuth.ts`), plus an `issuedAt` timestamp that the auth
 * gate uses to enforce a server-side session lifetime (see `gate.ts` — a
 * stateless cookie can't be revoked, so capping its age is the only expiry
 * we can enforce).
 */
export function registerSession(app: FastifyInstance): void {
  const sessionSecret = process.env.SESSION_SECRET;
  if (!sessionSecret) {
    throw new Error(
      'SESSION_SECRET env var is required (32-byte hex — generate with `openssl rand -hex 32`)',
    );
  }

  app.register(fastifySecureSession, {
    key: Buffer.from(sessionSecret, 'hex'),
    cookie: {
      httpOnly: true,
      path: '/',
      // Every session carries full operator power and the state-changing
      // routes have no CSRF token, so don't rely on browser-default
      // SameSite behavior — Lax blocks cross-site POSTs while still
      // allowing the top-level GET navigations the OAuth flow needs.
      sameSite: 'lax',
      // Secure whenever the deployment itself is HTTPS (localhost dev and
      // the e2e test run over plain HTTP and must keep working).
      secure: (process.env.PUBLIC_BASE_URL ?? '').startsWith('https:'),
    },
  });
}
