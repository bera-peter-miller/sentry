import { createDecisionLogEntry } from '../decisionLog/repository.js';
import { createFinding } from '../findings/repository.js';
import { getTargetEnvironmentById } from '../targetEnvironments/repository.js';
import { evaluateBaselineCheck } from '../oracle/baselineCheck.js';
import { runFixtureSession } from '../runner/fixtureSession.js';
import type { Finding, Run } from '../types.js';

import { createRun } from './repository.js';

/** Thrown when `triggerRun` is asked to run against an unknown target environment. */
export class TargetEnvironmentNotFoundError extends Error {
  constructor(targetEnvironmentId: string) {
    super(`target environment not found: ${targetEnvironmentId}`);
    this.name = 'TargetEnvironmentNotFoundError';
  }
}

/**
 * Attempts to read a version/build SHA from a target environment's
 * `versionEndpoint`, if set.
 *
 * The response contract here is an explicitly deferred/unconfirmed
 * assumption (see the plan's Risks section): we assume, if the request
 * succeeds, the endpoint returns JSON shaped like `{ "sha": "..." }` and we
 * read a `.sha` field if present. Any failure along the way — unreachable
 * host, non-2xx status, non-JSON body, missing `.sha` field — is treated as
 * "no version available" rather than a hard error, since this signal is a
 * nice-to-have on a `Run`/`Finding`, never a reason to fail the run itself.
 */
async function resolveVersionSha(
  baseUrl: string,
  versionEndpoint: string | undefined,
): Promise<string | undefined> {
  if (!versionEndpoint) {
    return undefined;
  }

  try {
    const url = new URL(versionEndpoint, baseUrl);
    const response = await fetch(url);
    if (!response.ok) {
      return undefined;
    }

    const body: unknown = await response.json();
    if (typeof body === 'object' && body !== null && 'sha' in body) {
      const sha = (body as { sha: unknown }).sha;
      return typeof sha === 'string' ? sha : undefined;
    }

    return undefined;
  } catch {
    return undefined;
  }
}

/**
 * Triggers one full run of the (single, hardcoded) fixture session against a
 * target environment, evaluates the baseline oracle, and persists the
 * results:
 *
 *  - Always inserts a `Run` row.
 *  - Inserts a `Finding` + `DecisionLogEntry` pair only when the baseline
 *    check reports a violation.
 *
 * Throws `TargetEnvironmentNotFoundError` if `targetEnvironmentId` doesn't
 * resolve to a target environment — the route layer maps that to a 404.
 */
export async function triggerRun(
  targetEnvironmentId: string,
): Promise<{ run: Run; finding?: Finding }> {
  const targetEnvironment = await getTargetEnvironmentById(targetEnvironmentId);
  if (!targetEnvironment) {
    throw new TargetEnvironmentNotFoundError(targetEnvironmentId);
  }

  const versionSha = await resolveVersionSha(
    targetEnvironment.baseUrl,
    targetEnvironment.versionEndpoint,
  );

  const events = await runFixtureSession(targetEnvironment.baseUrl);
  const verdict = evaluateBaselineCheck(events);

  const run = await createRun({
    targetEnvironmentId,
    outcome: verdict.violated ? 'violation' : 'clean',
    versionSha,
  });

  if (!verdict.violated) {
    return { run };
  }

  const finding = await createFinding({
    shape: 'baseline',
    tier: 'structural',
    service: targetEnvironment.serviceName,
    versionSha,
    attributionRefs: {
      runId: run.id,
      targetEnvironmentId,
      synthesisSource: 'hardcoded-fixture-v1',
    },
  });

  const reason = verdict.violations.map((v) => `${v.class}: ${v.detail}`).join('; ');

  await createDecisionLogEntry({
    findingId: finding.id,
    // Stubbed per the walking-skeleton plan — real auth/identity lands in a
    // later story, so every decision-log entry is attributed to a fixed
    // system actor for now.
    who: 'system',
    when: new Date().toISOString(),
    action: 'finding_created',
    reason,
    priorState: null,
    newState: finding,
  });

  return { run, finding };
}
