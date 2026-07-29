import { randomUUID } from 'node:crypto';

import { getPool } from '../db/pool.js';
import type { TargetEnvironment } from '../types.js';

import type { CreateTargetEnvironmentBody } from './schema.js';

interface TargetEnvironmentRow {
  id: string;
  base_url: string;
  auth_material: string;
  service_name: string;
  version_endpoint: string | null;
  created_at: string | Date;
}

function rowToTargetEnvironment(row: TargetEnvironmentRow): TargetEnvironment {
  return {
    id: row.id,
    baseUrl: row.base_url,
    authMaterial: row.auth_material,
    serviceName: row.service_name,
    versionEndpoint: row.version_endpoint ?? undefined,
    createdAt: row.created_at instanceof Date ? row.created_at.toISOString() : row.created_at,
  };
}

/**
 * Inserts a new target environment row. Generates `id` and `createdAt`
 * here (the table has no DB-side defaults for either column).
 */
export async function createTargetEnvironment(
  body: CreateTargetEnvironmentBody,
): Promise<TargetEnvironment> {
  const id = randomUUID();
  const createdAt = new Date().toISOString();

  const { rows } = await getPool().query<TargetEnvironmentRow>(
    `INSERT INTO target_environments
       (id, base_url, auth_material, service_name, version_endpoint, created_at)
     VALUES ($1, $2, $3, $4, $5, $6)
     RETURNING id, base_url, auth_material, service_name, version_endpoint, created_at`,
    [
      id,
      body.baseUrl,
      body.authMaterial,
      body.serviceName,
      body.versionEndpoint ?? null,
      createdAt,
    ],
  );

  return rowToTargetEnvironment(rows[0]);
}

/** Fetches a target environment by id, or `undefined` if none exists. */
export async function getTargetEnvironmentById(
  id: string,
): Promise<TargetEnvironment | undefined> {
  const { rows } = await getPool().query<TargetEnvironmentRow>(
    `SELECT id, base_url, auth_material, service_name, version_endpoint, created_at
     FROM target_environments
     WHERE id = $1`,
    [id],
  );

  return rows[0] ? rowToTargetEnvironment(rows[0]) : undefined;
}
