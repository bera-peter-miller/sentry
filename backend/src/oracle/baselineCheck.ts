import type { BaselineVerdict, CollectedEvents } from '../types.js';

/**
 * Evaluates the always-on baseline oracle check against a set of events
 * collected during a Playwright session replay.
 *
 * Pure function: no I/O, no browser, no DB — just data in, data out.
 */
export function evaluateBaselineCheck(events: CollectedEvents): BaselineVerdict {
  const violations: BaselineVerdict['violations'] = [];

  if (events.assertionError) {
    violations.push({
      class: 'assertion_failure',
      detail: events.assertionError.message,
    });
  }

  for (const pageError of events.pageErrors) {
    violations.push({ class: 'pageerror', detail: pageError.message });
  }

  for (const consoleMessage of events.consoleMessages) {
    if (consoleMessage.type === 'error') {
      violations.push({ class: 'console_error', detail: consoleMessage.text });
    }
  }

  for (const response of events.responses) {
    if (response.status >= 500) {
      violations.push({
        class: 'http_5xx',
        detail: `${response.status} from ${response.url}`,
      });
    }
  }

  if (violations.length === 0) {
    return { violated: false, violations: [] };
  }

  return { violated: true, violations };
}
