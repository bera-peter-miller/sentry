import type { FastifyInstance } from 'fastify';

import { TargetEnvironmentNotFoundError, triggerRun } from './service.js';

/**
 * Fastify plugin registering the run-trigger route. Does not create its own
 * server/listener — a later unit registers this against the shared app
 * instance.
 */
export function runRoutes(app: FastifyInstance): void {
  app.post<{ Params: { id: string } }>(
    '/target-environments/:id/runs',
    async (request, reply) => {
      try {
        if (!request.user) {
          // Unreachable in practice: the auth gate already ran on this
          // non-`/auth/*` route and would have rejected an unauthenticated
          // request before the handler runs. Not a real auth gap.
          return reply.status(500).send({ error: 'internal server error' });
        }

        // Synchronous for now; move to job/queue + 202 + GET status — see
        // https://github.com/bera-peter-miller/sentry/issues/4
        const { run, finding } = await triggerRun(request.params.id, request.user);
        return reply.status(201).send({ run, finding: finding ?? null });
      } catch (err) {
        if (err instanceof TargetEnvironmentNotFoundError) {
          return reply.status(404).send({ error: 'target environment not found' });
        }

        request.log.error(err);
        return reply.status(500).send({ error: 'internal server error' });
      }
    },
  );
}
