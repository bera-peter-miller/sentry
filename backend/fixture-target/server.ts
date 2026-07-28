import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import Fastify from 'fastify';

/**
 * Fixture target app: a tiny fake stand-in for Rocket (backend) +
 * Launchpad (frontend), checked in purely as a local dev/test double so
 * later walking-skeleton units (the Playwright runner, the e2e test) have
 * something real to run sessions against.
 *
 * This is NOT part of Sentry's own API — it's a separate standalone
 * server. Two modes are supported via a `mode` query param, exercised by
 * both routes below:
 *
 *   - clean:  a healthy page/response, no errors.
 *   - broken: the page throws an uncaught client-side exception on load
 *             (surfaces as a Playwright `pageerror`) and separately logs
 *             a real `console.error` from the body of a failed fetch call
 *             (surfaces as a Playwright `console` event of type "error").
 *
 * Fixed default port 4001, overridable via FIXTURE_TARGET_PORT.
 */

const DEFAULT_PORT = 4001;
const PORT = process.env.FIXTURE_TARGET_PORT ? Number(process.env.FIXTURE_TARGET_PORT) : DEFAULT_PORT;

const __dirname = dirname(fileURLToPath(import.meta.url));
const template = readFileSync(join(__dirname, 'index.html'), 'utf-8');

type Mode = 'clean' | 'broken';

/** Reads the `mode` query param, defaulting to "clean" for anything else. */
function normalizeMode(raw: unknown): Mode {
  return raw === 'broken' ? 'broken' : 'clean';
}

// Throws synchronously (uncaught -> Playwright `pageerror`), and separately
// kicks off a fetch whose failure is logged via a real `console.error` call
// in normal page JS (not injected directly by the server) -> Playwright
// `console` event of type "error".
const BROKEN_SCRIPT = `<script>
      fetch('/api/widget?mode=broken')
        .then(function (res) {
          return res.json().then(function (body) {
            return { ok: res.ok, body: body };
          });
        })
        .then(function (result) {
          if (!result.ok) {
            console.error('widget fetch failed:', result.body);
          }
        });
      throw new Error('simulated frontend crash');
    </script>`;

// Renders differently per mode so a Playwright assertion against page
// content (not just events) has something real to fail on in broken mode —
// otherwise the runner's hardcoded assertion never exercises the
// `assertion_failure` baseline-check class end-to-end.
function renderPage(mode: Mode): string {
  return template
    .replace('<!--FIXTURE_TARGET_STATUS-->', mode === 'broken' ? 'degraded' : 'healthy')
    .replace('<!--FIXTURE_TARGET_SCRIPT-->', mode === 'broken' ? BROKEN_SCRIPT : '');
}

const app = Fastify({ logger: true });

app.get('/', async (request, reply) => {
  const { mode } = request.query as { mode?: string };
  reply.type('text/html').send(renderPage(normalizeMode(mode)));
});

app.get('/api/widget', async (request, reply) => {
  const { mode } = request.query as { mode?: string };
  if (normalizeMode(mode) === 'broken') {
    reply.code(500).send({ error: 'simulated backend error' });
    return;
  }
  reply.code(200).send({ widget: 'ok', mode: 'clean' });
});

app.listen({ port: PORT, host: '0.0.0.0' }, (err) => {
  if (err) {
    app.log.error(err);
    process.exit(1);
  }
});
