import { expect } from '@playwright/test';
import { chromium } from 'playwright';

import type { CollectedEvents } from '../types.js';
import { createEventCollector } from './events.js';

/**
 * Runs one hardcoded Playwright session against `baseUrl` and returns the
 * `CollectedEvents` observed along the way (console messages, page errors,
 * responses, and — if the hardcoded assertion fails — an assertion error).
 *
 * The caller is responsible for appending any `?mode=...` (or other) query
 * params onto `baseUrl` before calling this. This walking skeleton has
 * exactly one fixture session authored against one known fixture target, so
 * the assertion below is intentionally specific to that target's `#status`
 * marker (present in the real Rocket/Launchpad case, a session would assert
 * against that target's own UI instead).
 *
 * A failed assertion is a *collected* baseline-check signal, not a harness
 * failure, so it's caught here rather than left to propagate. Any other
 * unexpected exception (e.g. `page.goto` failing because the target is
 * unreachable) is a genuine harness failure and is left to propagate.
 */
export async function runFixtureSession(baseUrl: string): Promise<CollectedEvents> {
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext();
    const page = await context.newPage();
    const collector = createEventCollector(page);

    await page.goto(baseUrl);

    // Give async console/pageerror events (e.g. the fixture target's
    // broken-mode fetch-failure console.error, which fires inside a
    // `.then()`) time to arrive before we read back collected events.
    // Fixture-only: a fixed sleep is exactly the pattern that makes real
    // multi-step sessions flaky/slow. The real Session runner should lean
    // on event/selector waits (waitForResponse, waitForSelector, assertion
    // auto-waiting) instead of a fixed timeout — don't copy this pattern.
    await page.waitForTimeout(500);

    const events = collector.getEvents();

    try {
      // Asserts the fixture target's health marker reads "healthy" — true
      // in clean mode, false in broken mode (renders "degraded"), so this
      // exercises a genuine, real assertion_failure end to end rather than
      // an assertion that trivially always holds.
      await expect(page.locator('#status')).toHaveText('healthy');
    } catch (err) {
      events.assertionError = { message: err instanceof Error ? err.message : String(err) };
    }

    await context.close();
    return events;
  } finally {
    await browser.close();
  }
}
