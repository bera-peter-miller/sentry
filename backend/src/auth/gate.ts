import type { FastifyReply, FastifyRequest } from 'fastify';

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
  if (!user) {
    if (request.headers.accept?.includes('text/html')) {
      reply.redirect('/auth/login/google');
      return;
    }
    reply.status(401).send({ error: 'authentication required' });
    return;
  }

  request.user = user;
}
