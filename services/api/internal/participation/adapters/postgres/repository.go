// Package postgres implements the Department Participation repository.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/participation/application"
	"github.com/aice09/plm-platform/services/api/internal/participation/domain"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Repository struct{ DB *database.DB }

var _ application.Repository = (*Repository)(nil)

const cols = `id, project_id, department_id, organization_id, purpose, valid_from, valid_until, approval_ref,
	added_by, ended_by, end_reason, version, created_at`

func scan(row interface{ Scan(...any) error }) (*domain.Participation, error) {
	p := &domain.Participation{}
	err := row.Scan(&p.ID, &p.ProjectID, &p.DepartmentID, &p.OrganizationID, &p.Purpose, &p.ValidFrom, &p.ValidUntil,
		&p.ApprovalRef, &p.AddedBy, &p.EndedBy, &p.EndReason, &p.Version, &p.CreatedAt)
	return p, err
}

func (r *Repository) Create(ctx context.Context, p *domain.Participation) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO project_department_participation (`+cols+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			p.ID, p.ProjectID, p.DepartmentID, p.OrganizationID, p.Purpose, p.ValidFrom, p.ValidUntil, p.ApprovalRef,
			p.AddedBy, p.EndedBy, p.EndReason, p.Version, p.CreatedAt); err != nil {
			return database.MapError(err, "participation")
		}
		err := r.DB.Append(ctx, p.PendingEvents(), nil)
		p.ClearEvents()
		return err
	})
}

func (r *Repository) Save(ctx context.Context, p *domain.Participation, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		tag, err := r.DB.Q(ctx).Exec(ctx, `UPDATE project_department_participation SET valid_until=$3, ended_by=$4,
			end_reason=$5, version=$6 WHERE id=$1 AND version=$2`,
			p.ID, expectedVersion, p.ValidUntil, p.EndedBy, p.EndReason, p.Version)
		if err != nil {
			return database.MapError(err, "participation")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "participation changed concurrently")
		}
		err = r.DB.Append(ctx, p.PendingEvents(), nil)
		p.ClearEvents()
		return err
	})
}

// Open returns the participation in effect at `at`, locked inside a unit of work.
// The exclusion constraint allows one current row plus later, non-overlapping ones.
func (r *Repository) Open(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, at time.Time) (*domain.Participation, error) {
	lock := ""
	if r.DB.Q(ctx) != database.Querier(r.DB.Pool) {
		lock = " FOR UPDATE"
	}
	p, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM project_department_participation
		WHERE project_id=$1 AND department_id=$2 AND valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3)`+lock, projectID, dept, at))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return p, database.MapError(err, "participation")
}

func (r *Repository) Overlaps(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, from time.Time, until *time.Time) (bool, error) {
	var ok bool
	err := r.DB.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_department_participation
		WHERE project_id=$1 AND department_id=$2
		AND tstzrange(valid_from, COALESCE(valid_until, 'infinity')) && tstzrange($3, COALESCE($4::timestamptz, 'infinity')))`,
		projectID, dept, from, until).Scan(&ok)
	return ok, err
}

func (r *Repository) List(ctx context.Context, projectID kernel.ID, at time.Time) ([]domain.Participation, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM project_department_participation
		WHERE project_id=$1 AND valid_from <= $2 AND (valid_until IS NULL OR valid_until > $2)
		ORDER BY valid_from, id`, projectID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Participation{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
