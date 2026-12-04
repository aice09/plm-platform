-- Findings of directory reconciliation (dissolved or moved departments).
CREATE TABLE directory_drift (
    id            bigserial PRIMARY KEY,
    kind          text NOT NULL,
    department_id text NOT NULL,
    project_id    uuid NOT NULL REFERENCES projects (id),
    detected_at   timestamptz NOT NULL,
    resolved_at   timestamptz,
    seen          boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX directory_drift_open ON directory_drift (kind, department_id, project_id) WHERE resolved_at IS NULL;
