# 03 — Attribution-only authentication

**What to build:** Login via OAuth against the org's existing IdP (GitHub / Google Workspace / Okta). Every dashboard user has equal "operator" powers — there is no roles table and no authorization tier to design. The sole purpose of auth is that every decision-log entry's `who` field is a real, traceable identity instead of the stub introduced in the walking skeleton (02).

**Blocked by:** 02 — Walking skeleton (needs the app + decision log to attach real identity to).

**Status:** ready-for-agent

- [ ] A user can log in via OAuth against the org's IdP
- [ ] No local user management and no roles/permissions table exist
- [ ] Every decision-log entry created after login records the authenticated user's real identity as `who`
- [ ] The walking skeleton's stubbed `who` value is replaced by the authenticated identity for all new entries
- [ ] An unauthenticated user cannot reach the dashboard
