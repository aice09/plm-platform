-- Resource Management System (RMS) integration (ADR-0016).
-- Requests are the command queue: a row is written with its journal event in the
-- create transaction, then the worker submits it to RMS with dispatch columns.

-- Project-linked resource requests. Quantities are units; there is no money here.
CREATE TABLE rms_resource_requests (
    id               uuid PRIMARY KEY,
    project_id       uuid NOT NULL REFERENCES projects (id),
    resource_type    text NOT NULL CHECK (resource_type ~ '^[a-z][a-z0-9_]{1,40}$'),
    quantity         bigint NOT NULL CHECK (quantity > 0),
    region           text NOT NULL DEFAULT '' CHECK (length(region) <= 64),
    purpose          text NOT NULL DEFAULT '' CHECK (length(purpose) <= 500),
    requested_by     text NOT NULL,
    status           text NOT NULL CHECK (status IN ('PENDING','RUNNING','SUCCEEDED','FAILED')),
    rms_operation_id text NOT NULL DEFAULT '',
    failure_reason   text NOT NULL DEFAULT '',
    attempts         integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error       text NOT NULL DEFAULT '',
    next_attempt_at  timestamptz NOT NULL,
    accepted_at      timestamptz, -- set when RMS accepted the request; RUNNING age is measured from it
    version          bigint NOT NULL,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    CHECK (status <> 'RUNNING' OR rms_operation_id <> ''),
    CHECK (status <> 'FAILED' OR failure_reason <> '')
);
CREATE INDEX rms_requests_project_idx ON rms_resource_requests (project_id, created_at);
CREATE INDEX rms_requests_due_idx ON rms_resource_requests (next_attempt_at) WHERE status IN ('PENDING','RUNNING');
CREATE TRIGGER rms_requests_no_delete BEFORE DELETE ON rms_resource_requests FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

-- Read model of the resources RMS reports for a project. RMS is authoritative:
-- rows are only created from a SUCCEEDED operation or refreshed by reconciliation.
CREATE TABLE rms_resources (
    rms_resource_id  text PRIMARY KEY CHECK (rms_resource_id <> ''),
    project_id       uuid NOT NULL REFERENCES projects (id),
    request_id       uuid REFERENCES rms_resource_requests (id),
    resource_type    text NOT NULL,
    quantity         bigint NOT NULL CHECK (quantity >= 0),
    region           text NOT NULL DEFAULT '',
    status           text NOT NULL,
    synced_at        timestamptz NOT NULL
);
CREATE INDEX rms_resources_project_idx ON rms_resources (project_id);
CREATE TRIGGER rms_resources_no_delete BEFORE DELETE ON rms_resources FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

-- Findings of RMS reconciliation, shaped like directory_drift.
CREATE TABLE rms_drift (
    id              bigserial PRIMARY KEY,
    kind            text NOT NULL CHECK (kind IN ('missing_in_rms','unknown_to_plm','state_mismatch','project_conflict')),
    rms_resource_id text NOT NULL,
    project_id      uuid NOT NULL REFERENCES projects (id),
    detected_at     timestamptz NOT NULL,
    resolved_at     timestamptz,
    seen            boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX rms_drift_open ON rms_drift (kind, rms_resource_id, project_id) WHERE resolved_at IS NULL;
CREATE TRIGGER rms_drift_no_delete BEFORE DELETE ON rms_drift FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();
