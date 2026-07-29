import { buildApp } from './app.js';

/**
 * Real entrypoint for the Sentry backend (run via `npm run dev`). Distinct
 * from the fixture-target's port (4001) and Postgres's port (5433) so all
 * three can run side by side during local development.
 */
const DEFAULT_PORT = 3000;
const PORT = process.env.PORT ? Number(process.env.PORT) : DEFAULT_PORT;

const app = buildApp();

app
  .listen({ port: PORT, host: '0.0.0.0' })
  .then(() => {
    app.log.info(`Sentry backend listening on http://0.0.0.0:${PORT}`);
  })
  .catch((err) => {
    app.log.error(err);
    process.exit(1);
  });
