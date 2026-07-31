/**
 * Shared domain types for the Sentry backend walking skeleton.
 *
 * These are plain type declarations only — no runtime logic belongs in this
 * file. Every other unit imports these shapes rather than redeclaring them.
 */

/**
 * A target environment Sentry replays sessions against.
 *
 * `authMaterial` is redaction-sensitive: it must NEVER be serialized into a
 * `DecisionLogEntry.newState` (or `priorState`) or into any API response
 * body. Treat it the way you'd treat a raw secret/credential.
 */
export interface TargetEnvironment {
  id: string;
  baseUrl: string;
  authMaterial: string;
  serviceName: string;
  versionEndpoint?: string;
  createdAt: string;
}

export interface Run {
  id: string;
  targetEnvironmentId: string;
  startedAt: string;
  outcome: 'clean' | 'violation';
  versionSha?: string;
}

export interface AttributionRefs {
  runId: string;
  targetEnvironmentId: string;
  synthesisSource: 'hardcoded-fixture-v1';
}

export interface Finding {
  id: string;
  shape: 'baseline';
  tier: 'structural';
  service: string;
  versionSha?: string;
  attributionRefs: AttributionRefs;
  createdAt: string;
}

export interface DecisionLogEntry {
  id: string;
  findingId: string;
  who: string;
  when: string;
  action: string;
  reason: string;
  priorState: unknown | null;
  newState: unknown;
}

/**
 * The identity attached to a session once a user completes OAuth login.
 * Attribution-only: this is the sole shape of "who" Sentry tracks — there is
 * no roles/authorization tier.
 */
export interface AuthenticatedUser {
  email: string;
  name: string;
}

/**
 * The classes of baseline oracle violation the always-on check can detect.
 */
export type BaselineViolationClass =
  | 'assertion_failure'
  | 'pageerror'
  | 'console_error'
  | 'http_5xx';

/**
 * The shape produced by the Playwright runner (a later unit) while replaying
 * a session, and consumed by the baseline-check evaluator (a later unit).
 */
export interface CollectedEvents {
  consoleMessages: Array<{ type: string; text: string }>;
  pageErrors: Array<{ message: string }>;
  responses: Array<{ url: string; status: number }>;
  assertionError?: { message: string };
}

export interface BaselineVerdict {
  violated: boolean;
  violations: Array<{ class: BaselineViolationClass; detail: string }>;
}
