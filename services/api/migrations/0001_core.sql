-- PLM core schema: projects, provenance, ownership history, memberships,
-- approvals, append-only event journal, outbox/inbox, identity links.
-- Forward-only; never edit an applied migration, add a new one.

CREATE EXTENSION IF NOT EXISTS btree_gist; -- trusted extension (PG13+)

CREATE TABLE project_code_counters (
    prefix text    NOT NULL,
    year   integer NOT NULL,
    next   bigint  NOT NULL,
    PRIMARY KEY (prefix, year)
);

CREATE TABLE projects (
    id                    uuid PRIMARY KEY,
    code                  text NOT NULL UNIQUE,
    name                  text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    description           text NOT NULL DEFAULT '',
    objective             text NOT NULL,
    type                  text NOT NULL,
    classification        text NOT NULL CHECK (classification IN ('PUBLIC','INTERNAL','CONFIDENTIAL','RESTRICTED')),
    status                text NOT NULL,
    owner_organization_id text NOT NULL,
    primary_department_id text NOT NULL,
    sponsor_id            text NOT NULL,
    manager_id            text NOT NULL DEFAULT '',
    technical_lead_id     text NOT NULL DEFAULT '',
    governance_frozen     boolean NOT NULL DEFAULT false,
    freeze_reason         text NOT NULL DEFAULT '',
    version               bigint NOT NULL,
    created_at            timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL,
    activated_at          timestamptz,
    closed_at             timestamptz
);
CREATE INDEX projects_status_idx ON projects (status);
CREATE INDEX projects_owner_idx ON projects (owner_organization_id);
CREATE INDEX projects_dept_idx ON projects (primary_department_id);
CREATE INDEX projects_people_idx ON projects (sponsor_id, manager_id, technical_lead_id);
-- Projects are never deleted (spec §5.3, §17.3).
CREATE FUNCTION plm_forbid_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION '% rows are never deleted', TG_TABLE_NAME; END $$;
CREATE TRIGGER projects_no_delete BEFORE DELETE ON projects FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();
CREATE FUNCTION plm_code_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.code <> OLD.code OR NEW.id <> OLD.id THEN RAISE EXCEPTION 'project id and code are immutable'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER projects_code_immutable BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION plm_code_immutable();

-- Immutable provenance (spec §5.4). Only the first approval may be filled in once.
CREATE TABLE project_origins (
    project_id                     uuid PRIMARY KEY REFERENCES projects (id),
    initiator_id                   text NOT NULL,
    initiator_organization_id      text NOT NULL,
    initiator_department_id        text NOT NULL,
    sponsor_id                     text NOT NULL,
    original_owner_organization_id text NOT NULL,
    original_primary_department_id text NOT NULL,
    original_manager_id            text NOT NULL DEFAULT '',
    initiated_at                   timestamptz NOT NULL,
    approved_at                    timestamptz,
    approval_ref                   text NOT NULL DEFAULT '',
    data                           jsonb NOT NULL -- full Origin value object
);
CREATE INDEX project_origins_initiator_idx ON project_origins (initiator_id);
CREATE FUNCTION plm_origin_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.approved_at IS NULL AND NEW.approved_at IS NOT NULL
     AND (to_jsonb(NEW) - 'approved_at' - 'approval_ref' - 'data') = (to_jsonb(OLD) - 'approved_at' - 'approval_ref' - 'data')
     AND (NEW.data - 'approved_at' - 'approval_ref') = (OLD.data - 'approved_at' - 'approval_ref') THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'project provenance is immutable';
END $$;
CREATE TRIGGER project_origins_immutable BEFORE UPDATE ON project_origins FOR EACH ROW EXECUTE FUNCTION plm_origin_immutable();
CREATE TRIGGER project_origins_no_delete BEFORE DELETE ON project_origins FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

-- Effective-dated ownership; exactly one open period per project.
CREATE TABLE project_ownership_history (
    id                    bigserial PRIMARY KEY,
    project_id            uuid NOT NULL REFERENCES projects (id),
    owner_organization_id text NOT NULL,
    primary_department_id text NOT NULL,
    valid_from            timestamptz NOT NULL,
    valid_until           timestamptz,
    reason                text NOT NULL DEFAULT '',
    approval_ref          text NOT NULL DEFAULT '',
    transfer_request_id   uuid,
    CHECK (valid_until IS NULL OR valid_until >= valid_from)
);
CREATE UNIQUE INDEX project_ownership_current ON project_ownership_history (project_id) WHERE valid_until IS NULL;

-- Configurable project roles; system roles are seeded and cannot be removed.
CREATE TABLE project_roles (
    key              text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]{1,40}$'),
    name             text NOT NULL,
    permissions      text[] NOT NULL,
    external_allowed boolean NOT NULL DEFAULT false,
    system           boolean NOT NULL DEFAULT false
);
INSERT INTO project_roles (key, name, permissions, external_allowed, system) VALUES
 ('sponsor', 'Project Sponsor', '{project.read,project.update,project.lifecycle,members.read,history.read,finance.read,resources.read,governance.request}', false, true),
 ('owner', 'Project Owner', '{project.read,project.update,project.lifecycle,members.read,members.manage,departments.manage,history.read,history.export,finance.read,finance.request,resources.read,resources.request,governance.request}', false, true),
 ('manager', 'Project Manager', '{project.read,project.update,project.lifecycle,members.read,members.manage,departments.manage,history.read,finance.read,finance.request,resources.read,resources.request,governance.request}', false, true),
 ('technical_lead', 'Technical Lead', '{project.read,members.read,history.read,resources.read,resources.request}', false, true),
 ('admin', 'Project Administrator', '{project.read,project.update,members.read,members.manage,history.read}', false, true),
 ('contributor', 'Project Member / Contributor', '{project.read,members.read}', false, true),
 ('finance_reviewer', 'Finance Reviewer', '{project.read,finance.read,history.read}', false, true),
 ('security_reviewer', 'Security Reviewer', '{project.read,members.read,history.read}', false, true),
 ('data_steward', 'Data Steward', '{project.read,members.read,history.read,resources.read}', false, true),
 ('auditor', 'Auditor / Read-only Viewer', '{project.read,members.read,history.read,history.export,finance.read,resources.read}', false, true),
 ('external_collaborator', 'External Collaborator', '{project.read}', true, true);

CREATE TABLE project_members (
    id             uuid PRIMARY KEY,
    project_id     uuid NOT NULL REFERENCES projects (id),
    user_id        text NOT NULL,
    role_key       text NOT NULL REFERENCES project_roles (key),
    relationship   text NOT NULL,
    status         text NOT NULL CHECK (status IN ('ACTIVE','REMOVED','EXPIRED')),
    valid_from     timestamptz NOT NULL,
    valid_until    timestamptz,
    added_by       text NOT NULL,
    sponsor_id     text NOT NULL DEFAULT '',
    justification  text NOT NULL DEFAULT '',
    approval_ref   text NOT NULL DEFAULT '',
    removed_at     timestamptz,
    removed_by     text NOT NULL DEFAULT '',
    removal_reason text NOT NULL DEFAULT '',
    version        bigint NOT NULL,
    created_at     timestamptz NOT NULL,
    CHECK (valid_until IS NULL OR valid_until > valid_from),
    CHECK (relationship = 'INTERNAL' OR (sponsor_id <> '' AND valid_until IS NOT NULL)),
    -- one person holds a role at most once at any instant
    EXCLUDE USING gist (project_id WITH =, user_id WITH =, role_key WITH =,
        tstzrange(valid_from, COALESCE(LEAST(valid_until, removed_at), 'infinity')) WITH &&)
);
CREATE INDEX project_members_user_idx ON project_members (user_id, project_id);
CREATE INDEX project_members_expiry_idx ON project_members (valid_until) WHERE status = 'ACTIVE' AND valid_until IS NOT NULL;
CREATE TRIGGER project_members_no_delete BEFORE DELETE ON project_members FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

-- Participating departments (one primary department lives on projects).
CREATE TABLE project_department_participation (
    id              uuid PRIMARY KEY,
    project_id      uuid NOT NULL REFERENCES projects (id),
    department_id   text NOT NULL,
    organization_id text NOT NULL,
    purpose         text NOT NULL,
    valid_from      timestamptz NOT NULL,
    valid_until     timestamptz,
    approval_ref    text NOT NULL DEFAULT '',
    added_by        text NOT NULL,
    ended_by        text NOT NULL DEFAULT '',
    end_reason      text NOT NULL DEFAULT '',
    version         bigint NOT NULL,
    created_at      timestamptz NOT NULL,
    CHECK (valid_until IS NULL OR valid_until > valid_from),
    EXCLUDE USING gist (project_id WITH =, department_id WITH =,
        tstzrange(valid_from, COALESCE(valid_until, 'infinity')) WITH &&)
);
CREATE INDEX project_participation_dept_idx ON project_department_participation (department_id, project_id);
CREATE TRIGGER project_participation_no_delete BEFORE DELETE ON project_department_participation FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

CREATE TABLE approvals (
    id              uuid PRIMARY KEY,
    project_id      uuid NOT NULL REFERENCES projects (id),
    kind            text NOT NULL,
    status          text NOT NULL,
    payload         jsonb NOT NULL,
    reason          text NOT NULL,
    required_role   text NOT NULL,
    requested_by    text NOT NULL,
    requested_at    timestamptz NOT NULL,
    decided_by      text NOT NULL DEFAULT '',
    decided_at      timestamptz,
    decision_reason text NOT NULL DEFAULT '',
    executed_at     timestamptz,
    version         bigint NOT NULL,
    CHECK (decided_by = '' OR decided_by <> requested_by) -- separation of duties, defence in depth
);
CREATE INDEX approvals_queue_idx ON approvals (status, requested_at);
CREATE INDEX approvals_project_idx ON approvals (project_id, requested_at);
CREATE UNIQUE INDEX approvals_one_pending ON approvals (project_id, kind)
    WHERE status = 'PENDING' AND kind <> 'membership.external_access';
CREATE TRIGGER approvals_no_delete BEFORE DELETE ON approvals FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

-- Append-only, hash-chained event journal (spec §14).
CREATE TABLE project_events (
    seq            bigserial UNIQUE,
    id             uuid PRIMARY KEY,
    project_id     uuid NOT NULL REFERENCES projects (id),
    aggregate_type text NOT NULL,
    aggregate_id   uuid NOT NULL,
    type           text NOT NULL,
    schema_version integer NOT NULL,
    actor          jsonb NOT NULL,
    occurred_at    timestamptz NOT NULL,
    effective_at   timestamptz NOT NULL,
    reason         text NOT NULL DEFAULT '',
    approval_ref   text NOT NULL DEFAULT '',
    correlation_id text NOT NULL DEFAULT '',
    causation_id   text NOT NULL DEFAULT '',
    correction_of  uuid REFERENCES project_events (id),
    payload        jsonb NOT NULL,
    snapshot       jsonb, -- project state after the event (project aggregate only)
    prev_hash      bytea,
    hash           bytea NOT NULL
);
CREATE INDEX project_events_project_idx ON project_events (project_id, seq);
CREATE INDEX project_events_time_idx ON project_events (project_id, occurred_at);

CREATE FUNCTION plm_event_chain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- serialise appends per project so the chain is linear
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.project_id::text, 0));
  SELECT hash INTO NEW.prev_hash FROM project_events WHERE project_id = NEW.project_id ORDER BY seq DESC LIMIT 1;
  NEW.hash := sha256(convert_to(concat_ws('|', encode(NEW.prev_hash, 'hex'), NEW.id::text, NEW.project_id::text,
      NEW.aggregate_type, NEW.aggregate_id::text, NEW.type, NEW.actor::text,
      to_char(NEW.occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'), NEW.reason, NEW.approval_ref,
      NEW.payload::text), 'UTF8'));
  RETURN NEW;
END $$;
CREATE TRIGGER project_events_chain BEFORE INSERT ON project_events FOR EACH ROW EXECUTE FUNCTION plm_event_chain();
CREATE FUNCTION plm_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION '% is append-only; record a correction event instead', TG_TABLE_NAME; END $$;
CREATE TRIGGER project_events_append_only BEFORE UPDATE OR DELETE ON project_events FOR EACH ROW EXECUTE FUNCTION plm_append_only();
CREATE TRIGGER project_events_no_truncate BEFORE TRUNCATE ON project_events FOR EACH STATEMENT EXECUTE FUNCTION plm_append_only();

-- Transactional outbox: written in the same transaction as the event.
CREATE TABLE outbox (
    id           bigserial PRIMARY KEY,
    event_id     uuid NOT NULL UNIQUE REFERENCES project_events (id),
    topic        text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    available_at timestamptz NOT NULL DEFAULT now(),
    attempts     integer NOT NULL DEFAULT 0,
    last_error   text NOT NULL DEFAULT '',
    delivered_at timestamptz
);
CREATE INDEX outbox_pending_idx ON outbox (available_at) WHERE delivered_at IS NULL;

-- Inbox: consumer-side deduplication of integration messages.
CREATE TABLE inbox (
    consumer     text NOT NULL,
    message_id   text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, message_id)
);

-- API idempotency (Idempotency-Key header).
CREATE TABLE idempotency_keys (
    subject      text NOT NULL,
    key          text NOT NULL,
    method       text NOT NULL,
    path         text NOT NULL,
    request_hash bytea NOT NULL,
    status_code  integer,
    response     bytea,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (subject, key)
);

-- Keycloak (issuer, sub) -> stable Talaan entryUUID (ADR-0004).
CREATE TABLE identity_links (
    issuer         text NOT NULL,
    subject        text NOT NULL,
    talaan_user_id text NOT NULL,
    username       text NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    last_seen_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (issuer, subject)
);
CREATE INDEX identity_links_user_idx ON identity_links (talaan_user_id);

-- Non-authoritative cache of directory facts; freshness is explicit.
CREATE TABLE directory_cache (
    kind      text NOT NULL,
    id        text NOT NULL,
    data      jsonb NOT NULL,
    synced_at timestamptz NOT NULL,
    PRIMARY KEY (kind, id)
);
CREATE TABLE sync_state (
    name       text PRIMARY KEY,
    position   bigint NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
