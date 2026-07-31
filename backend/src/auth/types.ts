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
  }
}
