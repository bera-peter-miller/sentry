import type { FastifyInstance } from 'fastify';
import fastifySecureSession from '@fastify/secure-session';

/**
 * Registers a stateless, cookie-carried session (no server-side session
 * store, no users table — matches "no local user management" literally).
 * The cookie holds `{ email, name }` directly, set once at OAuth callback
 * time (see `googleOAuth.ts`).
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
    cookie: { httpOnly: true, path: '/' },
  });
}
