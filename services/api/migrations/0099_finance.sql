-- Finance (spec §8, §9; backlog FIN-1, FIN-2): project budgets with original and
-- revised versions, and effective-dated cost allocations by cost center.
-- Forward-only. Budget versions and allocation lines are never rewritten; a
-- plan is only closed (its valid_until is set once). Amounts are integer minor
-- units with an ISO 4217 code. Budget is a financial limit, never a quota.

CREATE TABLE project_budgets (
    id         uuid PRIMARY KEY,
    project_id uuid NOT NULL UNIQUE REFERENCES projects (id),
    currency   text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    version    bigint NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE TRIGGER project_budgets_no_delete BEFORE DELETE ON project_budgets FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();

CREATE TABLE project_budget_versions (
    budget_id         uuid NOT NULL REFERENCES project_budgets (id),
    version_no        integer NOT NULL CHECK (version_no >= 1),
    kind              text NOT NULL CHECK (kind IN ('ORIGINAL', 'REVISED')),
    amount_minor      bigint NOT NULL CHECK (amount_minor > 0),
    currency          text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    effective_from    timestamptz NOT NULL,
    approval_ref      text NOT NULL CHECK (approval_ref <> ''),
    reason            text NOT NULL CHECK (reason <> ''),
    impact_assessment text NOT NULL CHECK (impact_assessment <> ''),
    created_at        timestamptz NOT NULL,
    PRIMARY KEY (budget_id, version_no),
    CHECK ((version_no = 1) = (kind = 'ORIGINAL'))
);
CREATE TRIGGER project_budget_versions_append_only BEFORE UPDATE OR DELETE ON project_budget_versions
    FOR EACH ROW EXECUTE FUNCTION plm_append_only();

-- One cost allocation plan is effective at any instant (EXCLUDE). A plan is
-- closed by setting valid_until once; nothing else changes.
CREATE TABLE project_cost_allocation_plans (
    id           uuid PRIMARY KEY,
    project_id   uuid NOT NULL REFERENCES projects (id),
    valid_from   timestamptz NOT NULL,
    valid_until  timestamptz,
    approval_ref text NOT NULL CHECK (approval_ref <> ''),
    set_by       text NOT NULL,
    reason       text NOT NULL CHECK (reason <> ''),
    created_at   timestamptz NOT NULL,
    CHECK (valid_until IS NULL OR valid_until >= valid_from),
    EXCLUDE USING gist (project_id WITH =, tstzrange(valid_from, COALESCE(valid_until, 'infinity')) WITH &&)
);
CREATE TRIGGER project_cost_allocation_plans_no_delete BEFORE DELETE ON project_cost_allocation_plans
    FOR EACH ROW EXECUTE FUNCTION plm_forbid_delete();
CREATE FUNCTION plm_plan_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.valid_until IS NULL AND NEW.valid_until IS NOT NULL
     AND (to_jsonb(NEW) - 'valid_until') = (to_jsonb(OLD) - 'valid_until') THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'cost allocation plans are immutable; only their end can be recorded, once';
END $$;
CREATE TRIGGER project_cost_allocation_plans_immutable BEFORE UPDATE ON project_cost_allocation_plans
    FOR EACH ROW EXECUTE FUNCTION plm_plan_immutable();

-- Lines snapshot the organization and department at the time of allocation, so
-- history stays attributed after a primary department transfer.
CREATE TABLE project_cost_allocations (
    id              uuid PRIMARY KEY,
    plan_id         uuid NOT NULL REFERENCES project_cost_allocation_plans (id),
    cost_center     text NOT NULL CHECK (length(cost_center) BETWEEN 1 AND 64),
    organization_id text NOT NULL CHECK (organization_id <> ''),
    department_id   text NOT NULL CHECK (department_id <> ''),
    basis_points    integer NOT NULL CHECK (basis_points BETWEEN 1 AND 10000),
    UNIQUE (plan_id, cost_center, department_id)
);
CREATE TRIGGER project_cost_allocations_append_only BEFORE UPDATE OR DELETE ON project_cost_allocations
    FOR EACH ROW EXECUTE FUNCTION plm_append_only();

-- A plan's lines total exactly 100% (10000 basis points), checked at commit.
CREATE FUNCTION plm_plan_totals_whole() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE total integer;
BEGIN
  SELECT COALESCE(SUM(basis_points), 0) INTO total FROM project_cost_allocations WHERE plan_id = NEW.plan_id;
  IF total <> 10000 THEN
    RAISE EXCEPTION 'cost allocation lines must total 10000 basis points (got %)', total;
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER project_cost_allocations_total AFTER INSERT ON project_cost_allocations
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION plm_plan_totals_whole();
