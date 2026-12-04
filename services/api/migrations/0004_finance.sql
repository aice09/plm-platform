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
-- The budget's currency and project are fixed; only its version moves.
CREATE FUNCTION plm_budget_identity_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.currency IS DISTINCT FROM OLD.currency OR NEW.project_id IS DISTINCT FROM OLD.project_id THEN
    RAISE EXCEPTION 'the currency and project of a budget cannot change'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'project_budgets_identity_fixed';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER project_budgets_identity_fixed BEFORE UPDATE ON project_budgets FOR EACH ROW
    EXECUTE FUNCTION plm_budget_identity_fixed();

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

-- A plan has between 1 and 50 lines, and its lines total exactly 100% (10000
-- basis points). Checked at commit, for the plan row and for each line, so an
-- empty plan is refused too. shortcut: the 50-line cap is a conservative guess (ADR-0014), raise it with the owner's decision.
CREATE FUNCTION plm_plan_lines_whole(p_plan uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  n integer;
  total integer;
BEGIN
  SELECT COUNT(*), COALESCE(SUM(basis_points), 0) INTO n, total FROM project_cost_allocations WHERE plan_id = p_plan;
  IF n < 1 OR n > 50 THEN
    RAISE EXCEPTION 'a cost allocation plan needs 1 to 50 lines (got %)', n
      USING ERRCODE = 'check_violation', CONSTRAINT = 'project_cost_allocations_lines';
  END IF;
  IF total <> 10000 THEN
    RAISE EXCEPTION 'cost allocation lines must total 10000 basis points (got %)', total
      USING ERRCODE = 'check_violation', CONSTRAINT = 'project_cost_allocations_total';
  END IF;
END $$;
CREATE FUNCTION plm_plan_totals_whole() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM plm_plan_lines_whole(NEW.plan_id);
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER project_cost_allocations_total AFTER INSERT ON project_cost_allocations
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION plm_plan_totals_whole();
CREATE FUNCTION plm_plan_row_totals_whole() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM plm_plan_lines_whole(NEW.id);
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER project_cost_allocation_plans_totals AFTER INSERT ON project_cost_allocation_plans
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION plm_plan_row_totals_whole();
