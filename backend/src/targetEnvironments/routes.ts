import type { FastifyInstance } from 'fastify';

import type { TargetEnvironment } from '../types.js';

import { createTargetEnvironment, getTargetEnvironmentById } from './repository.js';
import { validateCreateTargetEnvironmentBody } from './schema.js';

const REDACTED = '[redacted]';

/** Replaces the real `authMaterial` with a fixed placeholder for API responses. */
function redact(targetEnvironment: TargetEnvironment): TargetEnvironment {
  return { ...targetEnvironment, authMaterial: REDACTED };
}

/**
 * Fastify plugin registering the target-environment routes. Does not create
 * its own server/listener — a later unit registers this against the shared
 * app instance.
 */
export function targetEnvironmentRoutes(app: FastifyInstance): void {
  app.post('/target-environments', async (request, reply) => {
    const validation = validateCreateTargetEnvironmentBody(request.body);
    if (!validation.valid) {
      return reply.status(400).send({ errors: validation.errors });
    }

    const created = await createTargetEnvironment(validation.body);
    return reply.status(201).send(redact(created));
  });

  app.get<{ Params: { id: string } }>('/target-environments/:id', async (request, reply) => {
    const found = await getTargetEnvironmentById(request.params.id);
    if (!found) {
      return reply.status(404).send({ error: 'target environment not found' });
    }

    return reply.status(200).send(redact(found));
  });
}
