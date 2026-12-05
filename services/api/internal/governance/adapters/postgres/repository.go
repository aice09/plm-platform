// Package postgres implements the Governance repository and the approval policy store.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/governance/application"
	"github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Repository struct{ DB *database.DB }

var (
	_ application.Repository  = (*Repository)(nil)
	_ application.PolicyStore = (*Repository)(nil)
)

const cols = `id, project_id, kind, status, payload, reason, required_role, steps, current_step, requested_by,
	requested_at, decided_by, decided_at, decision_reason, executed_at, version`

func scan(row interface{ Scan(...any) error }) (*domain.Approval, error) {
	a := &domain.Approval{}
	var payload, steps []byte
	if err := row.Scan(&a.ID, &a.ProjectID, &a.Kind, &a.Status, &payload, &a.Reason, &a.RequiredRole, &steps,
		&a.CurrentStep, &a.RequestedBy, &a.RequestedAt, &a.DecidedBy, &a.DecidedAt, &a.DecisionReason, &a.ExecutedAt,
		&a.Version); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(steps, &a.Steps); err != nil {
		return nil, err
	}
	return a, json.Unmarshal(payload, &a.Payload)
}

func (r *Repository) Create(ctx context.Context, a *domain.Approval) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		payload, _ := json.Marshal(a.Payload)
		steps, _ := json.Marshal(a.Steps)
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO approvals (id, project_id, kind, status, payload, reason,
			required_role, steps, current_step, requested_by, requested_at, decided_by, decided_at, decision_reason,
			executed_at, version) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			a.ID, a.ProjectID, a.Kind, a.Status, payload, a.Reason, a.RequiredRole, steps, a.CurrentStep, a.RequestedBy,
			a.RequestedAt, a.DecidedBy, a.DecidedAt, a.DecisionReason, a.ExecutedAt, a.Version); err != nil {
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
			executed_at=$7, version=$8, current_step=$9, required_role=$10 WHERE id=$1 AND version=$2`, a.ID, expectedVersion,
			a.Status, a.DecidedBy, a.DecidedAt, a.DecisionReason, a.ExecutedAt, a.Version, a.CurrentStep, a.RequiredRole)
		if err != nil {
			return database.MapError(err, "approval")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "approval changed concurrently")
		}
		for _, d := range a.NewDecisions() {
			if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO approval_decisions (approval_id, step, decided_by, decision,
				reason, decided_at) VALUES ($1,$2,$3,$4,$5,$6)`, a.ID, d.Step, d.DecidedBy, d.Decision, d.Reason, d.DecidedAt); err != nil {
				return database.MapError(err, "approval decision")
			}
		}
		a.ClearDecisions()
		err = r.DB.Append(ctx, a.PendingEvents(), nil)
		a.ClearEvents()
		return err
	})
}

// Get returns the approval with its decisions, locked for update inside a unit of work.
func (r *Repository) Get(ctx context.Context, id kernel.ID) (*domain.Approval, error) {
	lock := ""
	if r.DB.Q(ctx) != database.Querier(r.DB.Pool) {
		lock = " FOR UPDATE"
	}
	a, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM approvals WHERE id=$1`+lock, id))
	if err != nil {
		return nil, database.MapError(err, "approval")
	}
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT step, decided_by, decision, reason, decided_at FROM approval_decisions
		WHERE approval_id=$1 ORDER BY decided_at, decided_by`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d domain.Decision
		var by string
		if err := rows.Scan(&d.Step, &by, &d.Decision, &d.Reason, &d.DecidedAt); err != nil {
			return nil, err
		}
		d.DecidedBy = kernel.ExternalRef(by)
		a.Decisions = append(a.Decisions, d)
	}
	return a, rows.Err()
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

// LockProjects takes a transaction-scoped advisory lock per project, in the order given. The governance service
// passes ids sorted, and every change that involves a project takes the lock before its pending checks (LIN-9).
func (r *Repository) LockProjects(ctx context.Context, ids []kernel.ID) error {
	for _, id := range ids {
		if _, err := r.DB.Q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "project_change:"+id.String()); err != nil {
			return err
		}
	}
	return nil
}

// PendingInvolving finds an open approval whose project is one of ids, or that lists one of them as involved.
func (r *Repository) PendingInvolving(ctx context.Context, ids []kernel.ID) (*domain.Approval, error) {
	return r.pendingWhere(ctx, `(project_id::text = ANY($1) OR payload->'project_ids' ?| $1)`, idTexts(ids))
}

// PendingLineageOn finds an open lineage approval that lists the project as involved.
func (r *Repository) PendingLineageOn(ctx context.Context, id kernel.ID) (*domain.Approval, error) {
	return r.pendingWhere(ctx, `kind IN ('project.split','project.merge','project.spin_off') AND payload->'project_ids' ?| $1`,
		idTexts([]kernel.ID{id}))
}

func idTexts(ids []kernel.ID) []string {
	s := make([]string, 0, len(ids))
	for _, id := range ids {
		s = append(s, id.String())
	}
	return s
}

func (r *Repository) pendingWhere(ctx context.Context, cond string, arg any) (*domain.Approval, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM approvals WHERE status='PENDING' AND `+cond+` LIMIT 1`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return scan(rows)
}

// List pages by requested_at, id (keyset; cursor = id of the last row). Decisions are not loaded.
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
	if f.RequiredRoles != nil {
		add("required_role = ANY($%d)", f.RequiredRoles)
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

// Steps implements application.PolicyStore.
func (r *Repository) Steps(ctx context.Context, kind domain.Kind) ([]domain.Step, bool, error) {
	var raw []byte
	err := r.DB.Q(ctx).QueryRow(ctx, `SELECT steps FROM approval_policies WHERE kind=$1`, kind).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var steps []domain.Step
	return steps, true, json.Unmarshal(raw, &steps)
}

// All implements application.PolicyStore.
func (r *Repository) All(ctx context.Context) (map[domain.Kind][]domain.Step, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT kind, steps FROM approval_policies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.Kind][]domain.Step{}
	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err != nil {
			return nil, err
		}
		var steps []domain.Step
		if err := json.Unmarshal(raw, &steps); err != nil {
			return nil, err
		}
		out[domain.Kind(k)] = steps
	}
	return out, rows.Err()
}

// Put implements application.PolicyStore: an upsert of one kind's steps.
func (r *Repository) Put(ctx context.Context, kind domain.Kind, steps []domain.Step, m kernel.Meta) error {
	raw, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	_, err = r.DB.Q(ctx).Exec(ctx, `INSERT INTO approval_policies (kind, steps, updated_at, updated_by) VALUES ($1,$2,$3,$4)
		ON CONFLICT (kind) DO UPDATE SET steps=EXCLUDED.steps, updated_at=EXCLUDED.updated_at, updated_by=EXCLUDED.updated_by`,
		kind, raw, m.Now.UTC().Truncate(time.Microsecond), m.Actor.UserID)
	return database.MapError(err, "approval policy")
}

// Lock implements application.PolicyStore. An advisory transaction lock works for kinds without a row yet.
func (r *Repository) Lock(ctx context.Context, kind domain.Kind) error {
	_, err := r.DB.Q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "approval_policy:"+string(kind))
	return err
}
