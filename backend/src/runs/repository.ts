import { randomUUID } from 'node:crypto';

import { getPool } from '../db/pool.js';
import type { Run } from '../types.js';

interface RunRow {
  id: string;
  target_environment_id: string;
  started_at: string | Date;
  outcome: 'clean' | 'violation';
  version_sha: string | null;
}

function rowToRun(row: RunRow): Run {
  return {
    id: row.id,
    targetEnvironmentId: row.target_environment_id,
    startedAt: row.started_at instanceof Date ? row.started_at.toISOString() : row.started_at,
    outcome: row.outcome,
    versionSha: row.version_sha ?? undefined,
  };
}

/** The subset of `Run` a caller supplies when creating one. */
export interface CreateRunData {
  targetEnvironmentId: string;
  outcome: 'clean' | 'violation';
  versionSha?: string;
}

/**
 * Inserts a new run row. Generates `id` and `startedAt` here (the table has
 * no DB-side default for `started_at`).
 */
export async function createRun(data: CreateRunData): Promise<Run> {
  const id = randomUUID();
  const startedAt = new Date().toISOString();

  const { rows } = await getPool().query<RunRow>(
    `INSERT INTO runs (id, target_environment_id, started_at, outcome, version_sha)
     VALUES ($1, $2, $3, $4, $5)
     RETURNING id, target_environment_id, started_at, outcome, version_sha`,
    [id, data.targetEnvironmentId, startedAt, data.outcome, data.versionSha ?? null],
  );

  return rowToRun(rows[0]);
}
