import { randomUUID } from 'node:crypto';

import { getPool } from '../db/pool.js';
import type { DecisionLogEntry } from '../types.js';

interface DecisionLogRow {
  id: string;
  finding_id: string;
  who: string;
  when: string | Date;
  action: string;
  reason: string;
  prior_state: unknown | null;
  new_state: unknown;
}

function rowToDecisionLogEntry(row: DecisionLogRow): DecisionLogEntry {
  return {
    id: row.id,
    findingId: row.finding_id,
    who: row.who,
    when: row.when instanceof Date ? row.when.toISOString() : row.when,
    action: row.action,
    reason: row.reason,
    priorState: row.prior_state ?? null,
    newState: row.new_state,
  };
}

/** The subset of `DecisionLogEntry` a caller supplies when creating one. */
export interface CreateDecisionLogEntryData {
  findingId: string;
  who: string;
  when: string;
  action: string;
  reason: string;
  priorState: unknown | null;
  newState: unknown;
}

/**
 * Inserts a new decision-log row. Generates `id` here.
 *
 * Insert-only, deliberately: `decision_log` is Sentry's append-only,
 * reversible record of every state change (see `docs/adr` /
 * `migrations/0001_init.sql`). There is intentionally no update or delete
 * function in this module, and there must never be one — corrections are
 * modeled as new entries referencing the prior state, not as mutation of
 * history.
 */
export async function createDecisionLogEntry(
  data: CreateDecisionLogEntryData,
): Promise<DecisionLogEntry> {
  const id = randomUUID();

  const { rows } = await getPool().query<DecisionLogRow>(
    `INSERT INTO decision_log (id, finding_id, who, "when", action, reason, prior_state, new_state)
     VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
     RETURNING id, finding_id, who, "when", action, reason, prior_state, new_state`,
    [
      id,
      data.findingId,
      data.who,
      data.when,
      data.action,
      data.reason,
      data.priorState === null ? null : JSON.stringify(data.priorState),
      JSON.stringify(data.newState),
    ],
  );

  return rowToDecisionLogEntry(rows[0]);
}
