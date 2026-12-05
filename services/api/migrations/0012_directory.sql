-- ORG-4 step A (ADR-0021): PLM's own copy of the directory. Once a sync has succeeded these tables are the read
-- model. The ID is the source ID (Talaan entryUUID). Rows are never deleted: a row the source no longer returns is
-- marked inactive and keeps its ID. Idempotent: safe to apply again.

CREATE TABLE IF NOT EXISTS directory_organizations (
    id          text PRIMARY KEY,
    name        text NOT NULL,
    active      boolean NOT NULL,
    updated_at  timestamptz NOT NULL,
    seen_at     timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS directory_departments (
    id               text PRIMARY KEY,
    organization_id  text NOT NULL,
    name             text NOT NULL,
    active           boolean NOT NULL,
    updated_at       timestamptz NOT NULL,
    seen_at          timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS directory_departments_organization ON directory_departments (organization_id);

-- An active username is unique: a sign-in name never names two active people. An inactive row keeps its old
-- username, so the source can give it to a new entry. The check is deferred to commit, so one sync can move a
-- username from a removed entry to a new one, or swap two. Empty organization or department means none.
CREATE TABLE IF NOT EXISTS directory_users (
    id               text PRIMARY KEY,
    username         text NOT NULL,
    display_name     text NOT NULL,
    organization_id  text NOT NULL DEFAULT '',
    department_id    text NOT NULL DEFAULT '',
    relationship     text NOT NULL CHECK (relationship IN ('INTERNAL', 'EXTERNAL', 'RESEARCHER')),
    active           boolean NOT NULL,
    updated_at       timestamptz NOT NULL,
    seen_at          timestamptz NOT NULL,
    CONSTRAINT directory_users_active_username EXCLUDE USING btree (username WITH =) WHERE (active)
        DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX IF NOT EXISTS directory_users_organization ON directory_users (organization_id);
CREATE INDEX IF NOT EXISTS directory_users_username ON directory_users (username);

-- One row per sync run. A REQUESTED row is an administrator's "sync now"; the worker claims it (RUNNING).
-- At most one REQUESTED row exists at a time. error_code holds a code only, never raw error text or a DN.
CREATE TABLE IF NOT EXISTS directory_sync_runs (
    id           uuid PRIMARY KEY,
    started_at   timestamptz NOT NULL,
    finished_at  timestamptz,
    status       text NOT NULL CHECK (status IN ('REQUESTED', 'RUNNING', 'SUCCEEDED', 'FAILED')),
    error_code   text CHECK (error_code IN ('unreachable', 'timeout', 'tls_failed', 'bind_failed', 'mapping_failed', 'too_many_removals', 'internal')),
    added        integer NOT NULL DEFAULT 0 CHECK (added >= 0),
    updated      integer NOT NULL DEFAULT 0 CHECK (updated >= 0),
    deactivated  integer NOT NULL DEFAULT 0 CHECK (deactivated >= 0),
    CHECK (error_code IS NULL OR status = 'FAILED')
);
CREATE INDEX IF NOT EXISTS directory_sync_runs_started ON directory_sync_runs (started_at DESC);
CREATE INDEX IF NOT EXISTS directory_sync_runs_status_finished ON directory_sync_runs (status, finished_at);
CREATE UNIQUE INDEX IF NOT EXISTS directory_sync_runs_one_requested ON directory_sync_runs (status) WHERE status = 'REQUESTED';
