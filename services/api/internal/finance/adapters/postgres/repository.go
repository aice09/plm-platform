// Package postgres implements the Finance repository.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/finance/application"
	fdomain "github.com/aice09/plm-platform/services/api/internal/finance/domain"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Repository struct{ DB *database.DB }

var _ application.Repository = (*Repository)(nil)

const versionCols = `budget_id, version_no, kind, amount_minor, currency, effective_from, approval_ref, reason,
	impact_assessment, created_at`

func (r *Repository) Budget(ctx context.Context, projectID kernel.ID) (*fdomain.Budget, error) {
	lock := ""
	if r.DB.Q(ctx) != database.Querier(r.DB.Pool) {
		lock = " FOR UPDATE"
	}
	b := &fdomain.Budget{}
	err := r.DB.Q(ctx).QueryRow(ctx, `SELECT id, project_id, currency, version FROM project_budgets WHERE project_id=$1`+lock,
		projectID).Scan(&b.ID, &b.ProjectID, &b.Currency, &b.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, database.MapError(err, "budget")
	}
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+versionCols+` FROM project_budget_versions WHERE budget_id=$1 ORDER BY version_no`, b.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v fdomain.BudgetVersion
		if err := rows.Scan(&v.BudgetID, &v.VersionNo, &v.Kind, &v.AmountMinor, &v.Currency, &v.EffectiveFrom,
			&v.ApprovalRef, &v.Reason, &v.ImpactAssessment, &v.CreatedAt); err != nil {
			return nil, err
		}
		b.Versions = append(b.Versions, v)
	}
	return b, rows.Err()
}

// SaveBudget inserts the budget (expectedVersion 0) or updates its aggregate version,
// then stores the newest version and the events, in the caller's transaction.
func (r *Repository) SaveBudget(ctx context.Context, b *fdomain.Budget, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		q := r.DB.Q(ctx)
		if expectedVersion == 0 {
			if _, err := q.Exec(ctx, `INSERT INTO project_budgets (id, project_id, currency, version, created_at)
				VALUES ($1,$2,$3,$4,$5)`, b.ID, b.ProjectID, b.Currency, b.Version, b.Versions[0].CreatedAt); err != nil {
				return database.MapError(err, "budget")
			}
		} else {
			tag, err := q.Exec(ctx, `UPDATE project_budgets SET version=$3 WHERE id=$1 AND version=$2`, b.ID, expectedVersion, b.Version)
			if err != nil {
				return database.MapError(err, "budget")
			}
			if tag.RowsAffected() != 1 {
				return kernel.Errf(kernel.CodeVersionMismatch, "budget changed concurrently")
			}
		}
		v := b.Versions[len(b.Versions)-1]
		if _, err := q.Exec(ctx, `INSERT INTO project_budget_versions (`+versionCols+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, v.BudgetID, v.VersionNo, v.Kind, v.AmountMinor, v.Currency,
			v.EffectiveFrom, v.ApprovalRef, v.Reason, v.ImpactAssessment, v.CreatedAt); err != nil {
			return database.MapError(err, "budget version")
		}
		err := r.DB.Append(ctx, b.PendingEvents(), nil)
		b.ClearEvents()
		return err
	})
}

func (r *Repository) Allocations(ctx context.Context, projectID kernel.ID, at time.Time) ([]fdomain.Allocation, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT p.id, c.cost_center, c.organization_id, c.department_id, c.basis_points,
		p.valid_from, p.valid_until, p.approval_ref, p.set_by, p.reason
		FROM project_cost_allocation_plans p JOIN project_cost_allocations c ON c.plan_id = p.id
		WHERE p.project_id=$1 AND p.valid_from <= $2 AND (p.valid_until IS NULL OR p.valid_until > $2)
		ORDER BY c.cost_center, c.department_id`, projectID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []fdomain.Allocation{}
	for rows.Next() {
		var a fdomain.Allocation
		if err := rows.Scan(&a.PlanID, &a.CostCenter, &a.OrganizationID, &a.DepartmentID, &a.BasisPoints, &a.ValidFrom,
			&a.ValidUntil, &a.ApprovalRef, &a.SetBy, &a.Reason); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReplacePlan closes the open plan at the new plan's start and stores the new plan
// and its lines. The lines' 100% total is checked by the database at commit.
func (r *Repository) ReplacePlan(ctx context.Context, p *fdomain.Plan) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		q := r.DB.Q(ctx)
		if _, err := q.Exec(ctx, `UPDATE project_cost_allocation_plans SET valid_until=$2
			WHERE project_id=$1 AND valid_until IS NULL`, p.ProjectID, p.ValidFrom); err != nil {
			return database.MapError(err, "cost allocation plan")
		}
		if _, err := q.Exec(ctx, `INSERT INTO project_cost_allocation_plans (id, project_id, valid_from, valid_until,
			approval_ref, set_by, reason, created_at) VALUES ($1,$2,$3,NULL,$4,$5,$6,$3)`,
			p.ID, p.ProjectID, p.ValidFrom, p.ApprovalRef, p.SetBy, p.Reason); err != nil {
			return database.MapError(err, "cost allocation plan")
		}
		for _, l := range p.Lines {
			if _, err := q.Exec(ctx, `INSERT INTO project_cost_allocations (id, plan_id, cost_center, organization_id,
				department_id, basis_points) VALUES ($1,$2,$3,$4,$5,$6)`,
				kernel.NewID(), p.ID, l.CostCenter, l.OrganizationID, l.DepartmentID, l.BasisPoints); err != nil {
				return database.MapError(err, "cost allocation")
			}
		}
		err := r.DB.Append(ctx, p.PendingEvents(), nil)
		p.ClearEvents()
		return err
	})
}
