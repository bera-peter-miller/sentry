import type { AuthenticatedUser } from '../types.js';
// Side-effect import needed for TS to resolve the module-augmentation target
// below: @fastify/secure-session has no "exports" map, and under NodeNext
// resolution a bare `declare module` specifier for such a package doesn't
// resolve without one.
import '@fastify/secure-session';

declare module 'fastify' {
  interface FastifyRequest {
    user?: AuthenticatedUser;
  }
}

declare module '@fastify/secure-session' {
  interface SessionData {
    user?: AuthenticatedUser;
    /** Epoch ms of login, set at OAuth callback time; the auth gate rejects sessions older than SESSION_MAX_AGE_MS. */
    issuedAt?: number;
  }
}
