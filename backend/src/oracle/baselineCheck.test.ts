import { test } from 'node:test';
import assert from 'node:assert/strict';

import { evaluateBaselineCheck } from './baselineCheck.js';
import type { CollectedEvents } from '../types.js';

function emptyEvents(): CollectedEvents {
  return {
    consoleMessages: [],
    pageErrors: [],
    responses: [],
  };
}

test('all-clean events produce no violations', () => {
  const verdict = evaluateBaselineCheck(emptyEvents());
  assert.equal(verdict.violated, false);
  assert.deepEqual(verdict.violations, []);
});

test('an assertionError produces one assertion_failure violation', () => {
  const events: CollectedEvents = {
    ...emptyEvents(),
    assertionError: { message: 'expected 1 to equal 2' },
  };
  const verdict = evaluateBaselineCheck(events);
  assert.equal(verdict.violated, true);
  assert.deepEqual(verdict.violations, [
    { class: 'assertion_failure', detail: 'expected 1 to equal 2' },
  ]);
});

test('a pageErrors entry produces one pageerror violation', () => {
  const events: CollectedEvents = {
    ...emptyEvents(),
    pageErrors: [{ message: 'TypeError: cannot read property of undefined' }],
  };
  const verdict = evaluateBaselineCheck(events);
  assert.equal(verdict.violated, true);
  assert.deepEqual(verdict.violations, [
    { class: 'pageerror', detail: 'TypeError: cannot read property of undefined' },
  ]);
});

test('a console error message produces one console_error violation, but a log message does not', () => {
  const events: CollectedEvents = {
    ...emptyEvents(),
    consoleMessages: [
      { type: 'error', text: 'Uncaught ReferenceError: foo is not defined' },
      { type: 'log', text: 'just a log line' },
    ],
  };
  const verdict = evaluateBaselineCheck(events);
  assert.equal(verdict.violated, true);
  assert.deepEqual(verdict.violations, [
    { class: 'console_error', detail: 'Uncaught ReferenceError: foo is not defined' },
  ]);
});

test('a 500 response produces one http_5xx violation, but a 200 does not', () => {
  const events: CollectedEvents = {
    ...emptyEvents(),
    responses: [
      { url: 'https://example.test/api/broken', status: 500 },
      { url: 'https://example.test/api/ok', status: 200 },
    ],
  };
  const verdict = evaluateBaselineCheck(events);
  assert.equal(verdict.violated, true);
  assert.deepEqual(verdict.violations, [
    { class: 'http_5xx', detail: '500 from https://example.test/api/broken' },
  ]);
});

test('a combined case reports all violation classes at once', () => {
  const events: CollectedEvents = {
    assertionError: { message: 'assertion blew up' },
    pageErrors: [{ message: 'page blew up' }],
    consoleMessages: [
      { type: 'error', text: 'console blew up' },
      { type: 'log', text: 'noise' },
    ],
    responses: [
      { url: 'https://example.test/api/broken', status: 503 },
      { url: 'https://example.test/api/ok', status: 200 },
    ],
  };
  const verdict = evaluateBaselineCheck(events);
  assert.equal(verdict.violated, true);
  assert.deepEqual(verdict.violations, [
    { class: 'assertion_failure', detail: 'assertion blew up' },
    { class: 'pageerror', detail: 'page blew up' },
    { class: 'console_error', detail: 'console blew up' },
    { class: 'http_5xx', detail: '503 from https://example.test/api/broken' },
  ]);
});
