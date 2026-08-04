import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { FastifyReply, FastifyRequest } from 'fastify';

import { authGate, SESSION_MAX_AGE_MS } from './gate.js';
import type { AuthenticatedUser } from '../types.js';
import './types.js';

const ALICE: AuthenticatedUser = { email: 'alice@example-org.com', name: 'Alice' };

interface SessionState {
  user?: AuthenticatedUser;
  issuedAt?: number;
}

/**
 * Minimal hand-rolled doubles for the only surfaces the gate touches:
 * `request.url` / `request.headers.accept` / `request.session` and
 * `reply.redirect` / `reply.status().send()`. No Fastify instance needed.
 */
function fakeRequest(options: { url: string; accept?: string; session?: SessionState }) {
  const state: SessionState = { ...options.session };
  let deleted = false;
  const request = {
    url: options.url,
    headers: options.accept === undefined ? {} : { accept: options.accept },
    session: {
      get: (key: keyof SessionState) => state[key],
      delete: () => {
        deleted = true;
        state.user = undefined;
        state.issuedAt = undefined;
      },
    },
    user: undefined as AuthenticatedUser | undefined,
  };
  return { request: request as unknown as FastifyRequest, sessionDeleted: () => deleted };
}

function fakeReply() {
  const calls = { redirectedTo: undefined as string | undefined, statusCode: undefined as number | undefined };
  const reply = {
    redirect(location: string) {
      calls.redirectedTo = location;
      return reply;
    },
    status(code: number) {
      calls.statusCode = code;
      return reply;
    },
    send() {
      return reply;
    },
  };
  return { reply: reply as unknown as FastifyReply, calls };
}

test('/auth/* requests pass through untouched, session never consulted', async () => {
  const { request } = fakeRequest({ url: '/auth/login/google' });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.equal(calls.redirectedTo, undefined);
  assert.equal(calls.statusCode, undefined);
  assert.equal(request.user, undefined);
});

test('no session + Accept: text/html redirects to the login flow', async () => {
  const { request } = fakeRequest({ url: '/findings', accept: 'text/html,application/xhtml+xml' });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.equal(calls.redirectedTo, '/auth/login/google');
  assert.equal(calls.statusCode, undefined);
});

test('no session + non-browser request gets a 401', async () => {
  const { request } = fakeRequest({ url: '/findings' });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.equal(calls.statusCode, 401);
  assert.equal(calls.redirectedTo, undefined);
});

test('a valid, unexpired session populates request.user and falls through', async () => {
  const { request } = fakeRequest({
    url: '/findings',
    session: { user: ALICE, issuedAt: Date.now() - 1000 },
  });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.deepEqual(request.user, ALICE);
  assert.equal(calls.redirectedTo, undefined);
  assert.equal(calls.statusCode, undefined);
});

test('a session older than SESSION_MAX_AGE_MS is rejected and cleared', async () => {
  const { request, sessionDeleted } = fakeRequest({
    url: '/findings',
    session: { user: ALICE, issuedAt: Date.now() - SESSION_MAX_AGE_MS - 1000 },
  });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.equal(calls.statusCode, 401);
  assert.equal(request.user, undefined);
  assert.equal(sessionDeleted(), true, 'expired cookie should be cleared so the browser stops presenting it');
});

test('a legacy session with no issuedAt is treated as expired', async () => {
  const { request, sessionDeleted } = fakeRequest({
    url: '/findings',
    session: { user: ALICE },
  });
  const { reply, calls } = fakeReply();

  await authGate(request, reply);

  assert.equal(calls.statusCode, 401);
  assert.equal(sessionDeleted(), true);
});
