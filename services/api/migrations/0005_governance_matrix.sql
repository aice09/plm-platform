-- Approval matrix (spec §11.6, GOV-2) and governance catalogs (GOV-3).
-- Forward-only. A kind without an approval_policies row uses the single-step default in code,
-- so existing approvals (one step, plm-approver, quorum 1) keep their meaning.

-- Each approval carries the steps it was opened with, so a later policy change never alters it.
ALTER TABLE approvals ADD COLUMN steps jsonb NOT NULL DEFAULT '[{"role":"plm-approver","quorum":1}]'
    CHECK (jsonb_typeof(steps) = 'array' AND jsonb_array_length(steps) BETWEEN 1 AND 5);
ALTER TABLE approvals ADD COLUMN current_step integer NOT NULL DEFAULT 1 CHECK (current_step >= 1);

-- One decision per person per approval: a person never decides two steps of the same approval.
CREATE TABLE approval_decisions (
    approval_id uuid NOT NULL REFERENCES approvals (id),
    step        integer NOT NULL CHECK (step >= 1),
    decided_by  text NOT NULL,
    decision    text NOT NULL CHECK (decision IN ('APPROVE', 'REJECT')),
    reason      text NOT NULL,
    decided_at  timestamptz NOT NULL,
    PRIMARY KEY (approval_id, decided_by)
);
CREATE TRIGGER approval_decisions_no_delete BEFORE DELETE ON approval_decisions FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

CREATE TABLE approval_policies (
    kind       text PRIMARY KEY,
    steps      jsonb NOT NULL CHECK (jsonb_typeof(steps) = 'array' AND jsonb_array_length(steps) BETWEEN 1 AND 5),
    updated_at timestamptz NOT NULL,
    updated_by text NOT NULL
);

-- Classifications: the four seeded values are system rows (RESTRICTED drives ABAC) and cannot be
-- deactivated or deleted. Projects reference the catalog instead of a fixed CHECK list.
CREATE TABLE classifications (
    key    text PRIMARY KEY CHECK (key ~ '^[A-Z][A-Z_]{1,30}$'),
    name   text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    active boolean NOT NULL DEFAULT true,
    system boolean NOT NULL DEFAULT false
);
INSERT INTO classifications (key, name, active, system) VALUES
 ('PUBLIC', 'Public', true, true),
 ('INTERNAL', 'Internal', true, true),
 ('CONFIDENTIAL', 'Confidential', true, true),
 ('RESTRICTED', 'Restricted', true, true);
ALTER TABLE projects DROP CONSTRAINT projects_classification_check;
ALTER TABLE projects ADD CONSTRAINT projects_classification_fkey FOREIGN KEY (classification) REFERENCES classifications (key);

-- Project types: validated on write by the application; existing project types are seeded so
-- that no current project refers to an unknown type.
CREATE TABLE project_types (
    key    text PRIMARY KEY CHECK (key ~ '^[A-Z][A-Z0-9_]{1,40}$'),
    name   text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    active boolean NOT NULL DEFAULT true,
    system boolean NOT NULL DEFAULT false
);
INSERT INTO project_types (key, name, active, system) VALUES ('GENERAL', 'General', true, true);
INSERT INTO project_types (key, name, active, system)
    SELECT DISTINCT type, type, true, false FROM projects WHERE type ~ '^[A-Z][A-Z0-9_]{1,40}$'
    ON CONFLICT (key) DO NOTHING;

-- Administrative changes to governance configuration. Not a project event: the journal and its
-- hash chain are per project. Append-only.
CREATE TABLE admin_audit (
    id           bigserial PRIMARY KEY,
    occurred_at  timestamptz NOT NULL,
    actor        jsonb NOT NULL,
    action       text NOT NULL,
    target       text NOT NULL,
    reason       text NOT NULL,
    before_state jsonb,
    after_state  jsonb,
    correlation_id text NOT NULL DEFAULT ''
);
CREATE TRIGGER admin_audit_append_only BEFORE UPDATE OR DELETE ON admin_audit FOR EACH ROW EXECUTE FUNCTION plm_append_only();
CREATE TRIGGER admin_audit_no_truncate BEFORE TRUNCATE ON admin_audit FOR EACH STATEMENT EXECUTE FUNCTION plm_append_only();
