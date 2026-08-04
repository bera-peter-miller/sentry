import type { FastifyReply, FastifyRequest } from 'fastify';

/**
 * How long a login stays valid. The session is a stateless cookie with no
 * server-side store, so logout/offboarding can't revoke an already-issued
 * cookie — this cap is the only server-enforced bound on how long a stolen
 * or lingering cookie keeps working (short of rotating SESSION_SECRET,
 * which invalidates everyone's).
 */
export const SESSION_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;

/**
 * Global auth gate: requires a session on every route except `/auth/*` (the
 * login/callback/logout routes themselves, which must stay reachable to
 * establish a session in the first place). There's no route-plugin
 * encapsulation anywhere in this codebase — every route file is a plain
 * function invoked directly on `app` — so the exemption is by path prefix
 * rather than fastify's plugin scoping.
 *
 * Browser-facing requests (`Accept: text/html`) with no session are
 * redirected to the login flow; everything else (bare curl, JSON API calls)
 * gets a 401 so callers can detect the auth requirement programmatically.
 */
export async function authGate(request: FastifyRequest, reply: FastifyReply): Promise<void> {
  if (request.url.startsWith('/auth/')) {
    return;
  }

  const user = request.session.get('user');
  const issuedAt = request.session.get('issuedAt');
  const expired = issuedAt === undefined || Date.now() - issuedAt > SESSION_MAX_AGE_MS;

  if (!user || expired) {
    if (user) {
      // Expired (or pre-`issuedAt` legacy) session: clear it so the browser
      // stops presenting a cookie we'll never accept again.
      request.session.delete();
    }
    if (request.headers.accept?.includes('text/html')) {
      reply.redirect('/auth/login/google');
      return;
    }
    reply.status(401).send({ error: 'authentication required' });
    return;
  }

  request.user = user;
}
