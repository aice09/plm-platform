-- ADR-0020 step 1: the owner of each organization, as recorded by an administrator. At most one owner
-- per organization (the primary key). A clear deletes the row; the history is in admin_audit. No owners
-- are seeded, and nothing enforces them yet (SEC-9). Idempotent: safe to apply again.

CREATE TABLE IF NOT EXISTS organization_owners (
    org_id         text PRIMARY KEY,
    owner_user_id  text NOT NULL,
    set_by         jsonb NOT NULL,
    set_at         timestamptz NOT NULL,
    reason         text NOT NULL
);
