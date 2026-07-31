import Fastify, { type FastifyInstance } from 'fastify';

import { authGate } from './auth/gate.js';
import { registerGoogleOAuth } from './auth/googleOAuth.js';
import { registerSession } from './auth/session.js';
import './auth/types.js';
import { dashboardRoutes } from './dashboard/routes.js';
import { runRoutes } from './runs/routes.js';
import { targetEnvironmentRoutes } from './targetEnvironments/routes.js';

/**
 * Builds (but does not start) the Sentry backend's Fastify app, wiring
 * together every route plugin built across the walking-skeleton units:
 * target-environment registration, run triggering, and the read-only
 * findings dashboard — behind attribution-only OAuth login (SWO-4457). The
 * caller is responsible for calling `listen()`.
 */
export function buildApp(): FastifyInstance {
  const app = Fastify({ logger: true });

  registerSession(app);
  registerGoogleOAuth(app);
  app.addHook('onRequest', authGate);

  targetEnvironmentRoutes(app);
  runRoutes(app);
  dashboardRoutes(app);

  return app;
}
