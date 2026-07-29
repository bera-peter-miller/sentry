-- 0001_init.sql
-- Walking-skeleton schema: target environments, runs, findings, and the
-- append-only decision log. See backend/src/types.ts for the shapes these
-- tables mirror.

CREATE TABLE IF NOT EXISTS schema_migrations (
  id SERIAL PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE target_environments (
  id TEXT PRIMARY KEY,
  base_url TEXT NOT NULL,
  auth_material TEXT NOT NULL,
  service_name TEXT NOT NULL,
  version_endpoint TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  target_environment_id TEXT NOT NULL REFERENCES target_environments (id),
  started_at TIMESTAMPTZ NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('clean', 'violation')),
  version_sha TEXT
);

CREATE TABLE findings (
  id TEXT PRIMARY KEY,
  shape TEXT NOT NULL,
  tier TEXT NOT NULL,
  service TEXT NOT NULL,
  version_sha TEXT,
  attribution_refs JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Append-only, DB-enforced: no repository code should ever UPDATE or DELETE
-- rows in this table. It is Sentry's append-only, reversible decision log —
-- every state change is recorded here, never overwritten. The trigger below
-- rejects any UPDATE/DELETE outright; the app's own DB role is a superuser
-- (see backend/src/db/pool.ts), which bypasses GRANT/REVOKE privilege
-- checks, so a trigger — not a REVOKE — is what actually enforces this.
CREATE TABLE decision_log (
  id TEXT PRIMARY KEY,
  finding_id TEXT NOT NULL REFERENCES findings (id),
  who TEXT NOT NULL,
  "when" TIMESTAMPTZ NOT NULL,
  action TEXT NOT NULL,
  reason TEXT NOT NULL,
  prior_state JSONB,
  new_state JSONB NOT NULL
);

CREATE FUNCTION decision_log_forbid_mutation() RETURNS TRIGGER AS $$
BEGIN
  RAISE EXCEPTION 'decision_log is append-only: % is not permitted', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER decision_log_append_only
  BEFORE UPDATE OR DELETE ON decision_log
  FOR EACH ROW
  EXECUTE FUNCTION decision_log_forbid_mutation();
