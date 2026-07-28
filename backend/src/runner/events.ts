import type { Page } from 'playwright';

import type { CollectedEvents } from '../types.js';

/**
 * Attaches listeners to a Playwright `Page` and accumulates a
 * `CollectedEvents` object matching the shape the baseline-check oracle
 * (`oracle/baselineCheck.ts`) expects.
 *
 * Purely additive/observational: it never touches navigation or assertions,
 * so it can be attached before any page action and read at any point after.
 */
export function createEventCollector(page: Page): { getEvents(): CollectedEvents } {
  const events: CollectedEvents = {
    consoleMessages: [],
    pageErrors: [],
    responses: [],
  };

  page.on('console', (msg) => {
    events.consoleMessages.push({ type: msg.type(), text: msg.text() });
  });

  page.on('pageerror', (err) => {
    events.pageErrors.push({ message: err.message });
  });

  page.on('response', (res) => {
    events.responses.push({ url: res.url(), status: res.status() });
  });

  return {
    getEvents(): CollectedEvents {
      return events;
    },
  };
}
