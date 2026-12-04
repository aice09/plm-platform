// Package postgres implements the Project ports on PostgreSQL. Persistence
// rows are mapped to and from domain.State; domain types never see SQL.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/project/application"
	"github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Repository persists projects. Clock supplies business time for list filters.
type Repository struct {
	DB    *database.DB
	Clock kernel.Clock
}

var _ application.Repository = (*Repository)(nil)

const cols = `p.id, p.code, p.name, p.description, p.objective, p.type, p.classification, p.status,
	p.owner_organization_id, p.primary_department_id, p.sponsor_id, p.manager_id, p.technical_lead_id,
	p.governance_frozen, p.freeze_reason, p.version, p.created_at, p.updated_at, p.activated_at, p.closed_at, o.data`

func scan(row interface{ Scan(...any) error }) (domain.State, error) {
	var s domain.State
	var origin []byte
	err := row.Scan(&s.ID, &s.Code, &s.Name, &s.Description, &s.Objective, &s.Type, &s.Classification, &s.Status,
		&s.OwnerOrgID, &s.PrimaryDeptID, &s.SponsorID, &s.ManagerID, &s.TechLeadID, &s.GovernanceFrozen,
		&s.FreezeReason, &s.Version, &s.CreatedAt, &s.UpdatedAt, &s.ActivatedAt, &s.ClosedAt, &origin)
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(origin, &s.Origin)
}

func (r *Repository) Create(ctx context.Context, p *domain.Project) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		s := p.State()
		q := r.DB.Q(ctx)
		if _, err := q.Exec(ctx, `INSERT INTO projects (id, code, name, description, objective, type, classification,
			status, owner_organization_id, primary_department_id, sponsor_id, manager_id, technical_lead_id,
			governance_frozen, freeze_reason, version, created_at, updated_at) VALUES
			($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
			s.ID, s.Code, s.Name, s.Description, s.Objective, s.Type, s.Classification, s.Status, s.OwnerOrgID,
			s.PrimaryDeptID, s.SponsorID, s.ManagerID, s.TechLeadID, s.GovernanceFrozen, s.FreezeReason, s.Version,
			s.CreatedAt, s.UpdatedAt); err != nil {
			return database.MapError(err, "project "+s.Code)
		}
		o := s.Origin
		data, _ := json.Marshal(o)
		if _, err := q.Exec(ctx, `INSERT INTO project_origins (project_id, initiator_id, initiator_organization_id,
			initiator_department_id, sponsor_id, original_owner_organization_id, original_primary_department_id,
			original_manager_id, initiated_at, data) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			s.ID, o.InitiatorID, o.InitiatorOrgID, o.InitiatorDeptID, o.SponsorID, o.OriginalOwnerOrgID,
			o.OriginalPrimaryDept, o.OriginalManagerID, o.InitiatedAt, data); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO project_ownership_history (project_id, owner_organization_id,
			primary_department_id, valid_from, reason) VALUES ($1,$2,$3,$4,'initiation')`,
			s.ID, s.OwnerOrgID, s.PrimaryDeptID, s.CreatedAt); err != nil {
			return err
		}
		err := r.DB.Append(ctx, p.PendingEvents(), s)
		p.ClearEvents()
		return err
	})
}

func (r *Repository) Save(ctx context.Context, p *domain.Project, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		s := p.State()
		q := r.DB.Q(ctx)
		var prevOrg, prevDept string
		if err := q.QueryRow(ctx, `SELECT owner_organization_id, primary_department_id FROM projects WHERE id=$1`, s.ID).
			Scan(&prevOrg, &prevDept); err != nil {
			return database.MapError(err, "project")
		}
		tag, err := q.Exec(ctx, `UPDATE projects SET name=$3, description=$4, objective=$5, type=$6, classification=$7,
			status=$8, owner_organization_id=$9, primary_department_id=$10, sponsor_id=$11, manager_id=$12,
			technical_lead_id=$13, governance_frozen=$14, freeze_reason=$15, version=$16, updated_at=$17,
			activated_at=$18, closed_at=$19 WHERE id=$1 AND version=$2`,
			s.ID, expectedVersion, s.Name, s.Description, s.Objective, s.Type, s.Classification, s.Status, s.OwnerOrgID,
			s.PrimaryDeptID, s.SponsorID, s.ManagerID, s.TechLeadID, s.GovernanceFrozen, s.FreezeReason, s.Version,
			s.UpdatedAt, s.ActivatedAt, s.ClosedAt)
		if err != nil {
			return database.MapError(err, "project")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "project %s was changed concurrently; reload and retry", s.Code)
		}
		if s.Origin.ApprovedAt != nil { // first approval is the only provenance fact filled in later
			data, _ := json.Marshal(s.Origin)
			if _, err := q.Exec(ctx, `UPDATE project_origins SET approved_at=$2, approval_ref=$3, data=$4
				WHERE project_id=$1 AND approved_at IS NULL`, s.ID, s.Origin.ApprovedAt, s.Origin.ApprovalRef, data); err != nil {
				return err
			}
		}
		if prevOrg != string(s.OwnerOrgID) || prevDept != string(s.PrimaryDeptID) {
			if err := r.rollOwnership(ctx, p); err != nil {
				return err
			}
		}
		err = r.DB.Append(ctx, p.PendingEvents(), s)
		p.ClearEvents()
		return err
	})
}

// rollOwnership closes the current ownership period and opens the new one.
func (r *Repository) rollOwnership(ctx context.Context, p *domain.Project) error {
	s := p.State()
	var reason, approval string
	var transfer *kernel.ID
	for _, ev := range p.PendingEvents() {
		if ev.Type == domain.EvOwnerChanged || ev.Type == domain.EvPrimaryDepartmentChanged {
			reason, approval = ev.Reason, ev.ApprovalRef
			if m, ok := ev.Payload.(map[string]any); ok {
				if id, ok := m["transfer_request_id"].(kernel.ID); ok {
					transfer = &id
				}
			}
		}
	}
	q := r.DB.Q(ctx)
	if _, err := q.Exec(ctx, `UPDATE project_ownership_history SET valid_until=$2 WHERE project_id=$1 AND valid_until IS NULL`,
		s.ID, s.UpdatedAt); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO project_ownership_history (project_id, owner_organization_id, primary_department_id,
		valid_from, reason, approval_ref, transfer_request_id) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		s.ID, s.OwnerOrgID, s.PrimaryDeptID, s.UpdatedAt, reason, approval, transfer)
	return err
}

func (r *Repository) get(ctx context.Context, where string, arg any) (*domain.Project, error) {
	lock := ""
	if r.DB.Q(ctx) != database.Querier(r.DB.Pool) {
		lock = " FOR UPDATE OF p" // inside a unit of work: serialise writers on this project
	}
	s, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM projects p JOIN project_origins o ON o.project_id=p.id
		WHERE `+where+lock, arg))
	if err != nil {
		return nil, database.MapError(err, "project")
	}
	return domain.Rehydrate(s), nil
}

func (r *Repository) Get(ctx context.Context, id kernel.ID) (*domain.Project, error) {
	return r.get(ctx, "p.id=$1", id)
}

func (r *Repository) GetByCode(ctx context.Context, code string) (*domain.Project, error) {
	return r.get(ctx, "p.code=$1", code)
}

// List pages projects by code (keyset). VisibleTo restricts to projects where
// the user holds an effective membership or a direct responsibility.
func (r *Repository) List(ctx context.Context, f application.ListFilter) (kernel.Page[domain.State], error) {
	args := []any{f.Cursor, f.Limit + 1}
	where := "p.code > $1"
	// ph binds v and returns its placeholder. Only clauses that are added bind a
	// value, so the parameter count always matches the SQL.
	ph := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	add := func(cond string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND "+cond, len(args))
	}
	if f.VisibleTo != "" {
		u, now := ph(string(f.VisibleTo)), ph(r.Clock.Now()) // business "now" from the injected clock
		where += fmt.Sprintf(` AND (p.sponsor_id=%[1]s OR p.manager_id=%[1]s OR p.technical_lead_id=%[1]s OR EXISTS (
			SELECT 1 FROM project_members m WHERE m.project_id=p.id AND m.user_id=%[1]s AND m.status='ACTIVE'
			AND m.valid_from <= %[2]s AND (m.valid_until IS NULL OR m.valid_until > %[2]s)))`, u, now)
	}
	if f.Status != "" {
		add("p.status=$%d", f.Status)
	}
	if f.OwnerOrgID != "" {
		add("p.owner_organization_id=$%d", f.OwnerOrgID)
	}
	if f.DepartmentID != "" {
		dept, now := ph(f.DepartmentID), ph(r.Clock.Now())
		where += fmt.Sprintf(` AND (p.primary_department_id=%[1]s OR EXISTS (SELECT 1 FROM project_department_participation d
			WHERE d.project_id=p.id AND d.department_id=%[1]s AND (d.valid_until IS NULL OR d.valid_until > %[2]s)))`, dept, now)
	}
	if f.Classification != "" {
		add("p.classification=$%d", f.Classification)
	}
	if f.Query != "" {
		add("(p.name ILIKE '%%' || $%[1]d || '%%' OR p.code ILIKE '%%' || $%[1]d || '%%')", f.Query)
	}
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM projects p JOIN project_origins o ON o.project_id=p.id
		WHERE `+where+` ORDER BY p.code LIMIT $2`, args...)
	if err != nil {
		return kernel.Page[domain.State]{}, err
	}
	defer rows.Close()
	page := kernel.Page[domain.State]{Items: []domain.State{}}
	for rows.Next() {
		s, err := scan(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.NextCursor = page.Items[len(page.Items)-1].Code
			break
		}
		page.Items = append(page.Items, s)
	}
	return page, rows.Err()
}

// StateAt returns the snapshot recorded by the last project event at or before at.
func (r *Repository) StateAt(ctx context.Context, id kernel.ID, at time.Time) (domain.State, error) {
	var snap []byte
	err := r.DB.Q(ctx).QueryRow(ctx, `SELECT snapshot FROM project_events WHERE project_id=$1 AND aggregate_type='project'
		AND snapshot IS NOT NULL AND occurred_at <= $2 ORDER BY seq DESC LIMIT 1`, id, at).Scan(&snap)
	if err != nil {
		return domain.State{}, database.MapError(err, "project state at that time")
	}
	var s domain.State
	return s, json.Unmarshal(snap, &s)
}

// Codes allocates PREFIX-YYYY-NNNN codes from a counter row; codes are never reused.
type Codes struct{ DB *database.DB }

func (c *Codes) Next(ctx context.Context, prefix string, year int) (string, error) {
	var n int64
	err := c.DB.Q(ctx).QueryRow(ctx, `INSERT INTO project_code_counters (prefix, year, next) VALUES ($1,$2,2)
		ON CONFLICT (prefix, year) DO UPDATE SET next = project_code_counters.next + 1 RETURNING next - 1`, prefix, year).Scan(&n)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%04d-%04d", prefix, year, n), nil
}
