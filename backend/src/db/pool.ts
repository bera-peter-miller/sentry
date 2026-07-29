import { Pool } from 'pg';

/**
 * Default connection string for the throwaway Docker Postgres used across
 * the walking-skeleton units:
 *
 *   docker run -d --name sentry-postgres \
 *     -e POSTGRES_USER=sentry -e POSTGRES_PASSWORD=sentry -e POSTGRES_DB=sentry \
 *     -p 5433:5432 postgres:16
 *
 * Override via the DATABASE_URL env var (e.g. in CI or against a real
 * cluster).
 */
const DEFAULT_DATABASE_URL = 'postgres://sentry:sentry@localhost:5433/sentry';

let pool: Pool | undefined;

/** Returns the process-wide singleton `pg.Pool`, creating it on first use. */
export function getPool(): Pool {
  if (!pool) {
    pool = new Pool({
      connectionString: process.env.DATABASE_URL ?? DEFAULT_DATABASE_URL,
    });
  }
  return pool;
}
