import type { FastifyInstance } from 'fastify';

import { listFindings } from '../findings/repository.js';
import type { Finding } from '../types.js';

/**
 * Escapes a string for safe interpolation into HTML text/attribute content.
 * Hand-rolled on purpose (per plan) rather than pulling in a library.
 */
function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function renderFinding(finding: Finding): string {
  const versionSha = finding.versionSha ? escapeHtml(finding.versionSha) : 'unknown';
  const attribution = [
    `run: ${escapeHtml(finding.attributionRefs.runId)}`,
    `target environment: ${escapeHtml(finding.attributionRefs.targetEnvironmentId)}`,
    `synthesis source: ${escapeHtml(finding.attributionRefs.synthesisSource)}`,
  ].join(', ');

  return `
    <tr>
      <td>${escapeHtml(finding.id)}</td>
      <td>${escapeHtml(finding.shape)}</td>
      <td>${escapeHtml(finding.tier)}</td>
      <td>${escapeHtml(finding.service)}</td>
      <td>${versionSha}</td>
      <td>${attribution}</td>
      <td>${escapeHtml(finding.createdAt)}</td>
    </tr>`;
}

function renderPage(body: string): string {
  return `<!doctype html>
<html>
  <head>
    <meta charset="utf-8" />
    <title>Sentry findings</title>
  </head>
  <body>
    <h1>Findings</h1>
    ${body}
  </body>
</html>`;
}

/**
 * Fastify plugin registering the read-only findings dashboard. Renders a
 * hand-rolled HTML string (no templating engine) — not yet registered into
 * a running app; a later unit wires this in alongside the other routes.
 */
export function dashboardRoutes(app: FastifyInstance): void {
  app.get('/findings', async (_request, reply) => {
    const findings = await listFindings();

    if (findings.length === 0) {
      reply.type('text/html');
      return renderPage('<p>No findings</p>');
    }

    const rows = findings.map(renderFinding).join('');
    const body = `
    <table>
      <thead>
        <tr>
          <th>ID</th>
          <th>Shape</th>
          <th>Tier</th>
          <th>Service</th>
          <th>Version SHA</th>
          <th>Attribution</th>
          <th>Created At</th>
        </tr>
      </thead>
      <tbody>${rows}</tbody>
    </table>`;

    reply.type('text/html');
    return renderPage(body);
  });
}
