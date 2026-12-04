// Package postgres implements the Governance repository.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aice09/plm-platform/services/api/internal/governance/application"
	"github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Repository struct{ DB *database.DB }

var _ application.Repository = (*Repository)(nil)

const cols = `id, project_id, kind, status, payload, reason, required_role, requested_by, requested_at, decided_by,
	decided_at, decision_reason, executed_at, version`

func scan(row interface{ Scan(...any) error }) (*domain.Approval, error) {
	a := &domain.Approval{}
	var payload []byte
	if err := row.Scan(&a.ID, &a.ProjectID, &a.Kind, &a.Status, &payload, &a.Reason, &a.RequiredRole, &a.RequestedBy,
		&a.RequestedAt, &a.DecidedBy, &a.DecidedAt, &a.DecisionReason, &a.ExecutedAt, &a.Version); err != nil {
		return nil, err
	}
	return a, json.Unmarshal(payload, &a.Payload)
}

func (r *Repository) Create(ctx context.Context, a *domain.Approval) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		payload, _ := json.Marshal(a.Payload)
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO approvals (`+cols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			a.ID, a.ProjectID, a.Kind, a.Status, payload, a.Reason, a.RequiredRole, a.RequestedBy, a.RequestedAt,
			a.DecidedBy, a.DecidedAt, a.DecisionReason, a.ExecutedAt, a.Version); err != nil {
			return database.MapError(err, "approval")
		}
		err := r.DB.Append(ctx, a.PendingEvents(), nil)
		a.ClearEvents()
		return err
	})
}

func (r *Repository) Save(ctx context.Context, a *domain.Approval, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		tag, err := r.DB.Q(ctx).Exec(ctx, `UPDATE approvals SET status=$3, decided_by=$4, decided_at=$5, decision_reason=$6,
			executed_at=$7, version=$8 WHERE id=$1 AND version=$2`, a.ID, expectedVersion, a.Status, a.DecidedBy,
			a.DecidedAt, a.DecisionReason, a.ExecutedAt, a.Version)
		if err != nil {
			return database.MapError(err, "approval")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "approval changed concurrently")
		}
		err = r.DB.Append(ctx, a.PendingEvents(), nil)
		a.ClearEvents()
		return err
	})
}

func (r *Repository) Get(ctx context.Context, id kernel.ID) (*domain.Approval, error) {
	lock := ""
	if r.DB.Q(ctx) != database.Querier(r.DB.Pool) {
		lock = " FOR UPDATE"
	}
	a, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM approvals WHERE id=$1`+lock, id))
	return a, database.MapError(err, "approval")
}

func (r *Repository) PendingFor(ctx context.Context, projectID kernel.ID, kind domain.Kind) (*domain.Approval, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM approvals WHERE project_id=$1 AND kind=$2 AND status='PENDING' LIMIT 1`, projectID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return scan(rows)
}

// List pages by requested_at, id (keyset; cursor = id of the last row).
func (r *Repository) List(ctx context.Context, f application.ListFilter) (kernel.Page[domain.Approval], error) {
	args := []any{f.Limit + 1}
	where := "TRUE"
	add := func(cond string, v any) { args = append(args, v); where += fmt.Sprintf(" AND "+cond, len(args)) }
	if f.ProjectID != nil {
		add("project_id=$%d", *f.ProjectID)
	}
	if f.Status != "" {
		add("status=$%d", f.Status)
	}
	if f.Cursor != "" {
		id, err := kernel.ParseID(f.Cursor)
		if err != nil {
			return kernel.Page[domain.Approval]{}, err
		}
		add("(requested_at, id) > (SELECT requested_at, id FROM approvals WHERE id=$%d)", id)
	}
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM approvals WHERE `+where+` ORDER BY requested_at, id LIMIT $1`, args...)
	if err != nil {
		return kernel.Page[domain.Approval]{}, err
	}
	defer rows.Close()
	page := kernel.Page[domain.Approval]{Items: []domain.Approval{}}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.NextCursor = page.Items[len(page.Items)-1].ID.String()
			break
		}
		page.Items = append(page.Items, *a)
	}
	return page, rows.Err()
}
