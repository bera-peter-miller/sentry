import { randomUUID } from 'node:crypto';

import { getPool } from '../db/pool.js';
import type { AttributionRefs, Finding } from '../types.js';

interface FindingRow {
  id: string;
  shape: 'baseline';
  tier: 'structural';
  service: string;
  version_sha: string | null;
  attribution_refs: AttributionRefs;
  created_at: string | Date;
}

function rowToFinding(row: FindingRow): Finding {
  return {
    id: row.id,
    shape: row.shape,
    tier: row.tier,
    service: row.service,
    versionSha: row.version_sha ?? undefined,
    attributionRefs: row.attribution_refs,
    createdAt: row.created_at instanceof Date ? row.created_at.toISOString() : row.created_at,
  };
}

/** The subset of `Finding` a caller supplies when creating one. */
export interface CreateFindingData {
  shape: 'baseline';
  tier: 'structural';
  service: string;
  versionSha?: string;
  attributionRefs: AttributionRefs;
}

/**
 * Inserts a new finding row. Generates `id` and `createdAt` here (the table
 * has a DB-side default for `created_at`, but we generate it in code to
 * match the value returned to the caller precisely, same as other
 * repositories in this codebase).
 *
 * Insert-only: findings are never updated in place — corrections/decisions
 * about a finding are recorded as new `decision_log` entries instead.
 */
export async function createFinding(data: CreateFindingData): Promise<Finding> {
  const id = randomUUID();
  const createdAt = new Date().toISOString();

  const { rows } = await getPool().query<FindingRow>(
    `INSERT INTO findings (id, shape, tier, service, version_sha, attribution_refs, created_at)
     VALUES ($1, $2, $3, $4, $5, $6, $7)
     RETURNING id, shape, tier, service, version_sha, attribution_refs, created_at`,
    [
      id,
      data.shape,
      data.tier,
      data.service,
      data.versionSha ?? null,
      JSON.stringify(data.attributionRefs),
      createdAt,
    ],
  );

  return rowToFinding(rows[0]);
}

/**
 * Lists all findings, most recently created first. Used by the read-only
 * dashboard — no filtering/pagination yet in the walking skeleton.
 */
export async function listFindings(): Promise<Finding[]> {
  const { rows } = await getPool().query<FindingRow>(
    `SELECT id, shape, tier, service, version_sha, attribution_refs, created_at
     FROM findings
     ORDER BY created_at DESC`,
  );

  return rows.map(rowToFinding);
}
