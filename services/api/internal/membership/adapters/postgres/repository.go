// Package postgres implements Membership ports and the role catalog.
package postgres

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/membership/application"
	"github.com/aice09/plm-platform/services/api/internal/membership/domain"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Repository struct{ DB *database.DB }

var (
	_ application.Repository = (*Repository)(nil)
	_ authz.MembershipReader = (*Repository)(nil)
)

const cols = `id, project_id, user_id, role_key, relationship, status, valid_from, valid_until, added_by, sponsor_id,
	justification, approval_ref, removed_at, removed_by, removal_reason, version, created_at, sharing_notice_pending`

func scan(row interface{ Scan(...any) error }) (*domain.Membership, error) {
	m := &domain.Membership{}
	err := row.Scan(&m.ID, &m.ProjectID, &m.UserID, &m.RoleKey, &m.Relationship, &m.Status, &m.ValidFrom, &m.ValidUntil,
		&m.AddedBy, &m.SponsorID, &m.Justification, &m.ApprovalRef, &m.RemovedAt, &m.RemovedBy, &m.RemovalReason,
		&m.Version, &m.CreatedAt, &m.SharingNoticePending)
	return m, err
}

func (r *Repository) Create(ctx context.Context, m *domain.Membership) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO project_members (`+cols+`) VALUES
			($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
			m.ID, m.ProjectID, m.UserID, m.RoleKey, m.Relationship, m.Status, m.ValidFrom, m.ValidUntil, m.AddedBy,
			m.SponsorID, m.Justification, m.ApprovalRef, m.RemovedAt, m.RemovedBy, m.RemovalReason, m.Version, m.CreatedAt,
			m.SharingNoticePending); err != nil {
			return database.MapError(err, "membership")
		}
		err := r.DB.Append(ctx, m.PendingEvents(), nil)
		m.ClearEvents()
		return err
	})
}

func (r *Repository) Save(ctx context.Context, m *domain.Membership, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		tag, err := r.DB.Q(ctx).Exec(ctx, `UPDATE project_members SET status=$3, removed_at=$4, removed_by=$5,
			removal_reason=$6, version=$7, sharing_notice_pending=$8 WHERE id=$1 AND version=$2`,
			m.ID, expectedVersion, m.Status, m.RemovedAt, m.RemovedBy, m.RemovalReason, m.Version, m.SharingNoticePending)
		if err != nil {
			return database.MapError(err, "membership")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "membership changed concurrently")
		}
		err = r.DB.Append(ctx, m.PendingEvents(), nil)
		m.ClearEvents()
		return err
	})
}

func (r *Repository) Get(ctx context.Context, id kernel.ID) (*domain.Membership, error) {
	m, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM project_members WHERE id=$1`, id))
	return m, database.MapError(err, "membership")
}

func (r *Repository) List(ctx context.Context, projectID kernel.ID, at *time.Time, includeEnded bool) ([]domain.Membership, error) {
	sql := `SELECT ` + cols + ` FROM project_members WHERE project_id=$1`
	args := []any{projectID}
	if at != nil {
		// effective at the instant: independent of today's status, so history stays queryable
		sql += ` AND valid_from <= $2 AND (valid_until IS NULL OR valid_until > $2) AND (removed_at IS NULL OR removed_at > $2)`
		args = append(args, *at)
	} else if !includeEnded {
		sql += ` AND status='ACTIVE'`
	}
	rows, err := r.DB.Q(ctx).Query(ctx, sql+` ORDER BY valid_from, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Membership{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (r *Repository) HasOverlap(ctx context.Context, projectID kernel.ID, user kernel.ExternalRef, role string, from time.Time, until *time.Time) (bool, error) {
	var ok bool
	err := r.DB.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id=$1 AND user_id=$2
		AND role_key=$3 AND tstzrange(valid_from, COALESCE(LEAST(valid_until, removed_at), 'infinity'))
		&& tstzrange($4, COALESCE($5::timestamptz, 'infinity')))`, projectID, user, role, from, until).Scan(&ok)
	return ok, err
}

func (r *Repository) DueForExpiry(ctx context.Context, now time.Time, limit int) ([]*domain.Membership, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM project_members WHERE status='ACTIVE'
		AND valid_until IS NOT NULL AND valid_until <= $1 ORDER BY valid_until LIMIT $2 FOR UPDATE SKIP LOCKED`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Membership
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *Repository) ProjectsOf(ctx context.Context, user kernel.ExternalRef, at time.Time) ([]kernel.ID, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT DISTINCT project_id FROM project_members WHERE user_id=$1
		AND valid_from <= $2 AND (valid_until IS NULL OR valid_until > $2) AND (removed_at IS NULL OR removed_at > $2)`, user, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kernel.ID
	for rows.Next() {
		var id kernel.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ActiveMemberships lists every ACTIVE membership of a project. Revalidation reads each one's relationship from
// the directory, not from the stored column, so a grant that became external there is still checked (SHR-11).
func (r *Repository) ActiveMemberships(ctx context.Context, projectID kernel.ID) ([]kernel.ID, error) {
	return r.ids(ctx, `SELECT id FROM project_members WHERE project_id=$1 AND status='ACTIVE' ORDER BY id`, projectID)
}

// NoticeDue lists up to limit memberships whose Data Sharing notice is owed. It takes no lock.
func (r *Repository) NoticeDue(ctx context.Context, limit int) ([]kernel.ID, error) {
	return r.ids(ctx, `SELECT id FROM project_members WHERE sharing_notice_pending ORDER BY id LIMIT $1`, limit)
}

// ClaimNotice locks one membership whose notice is owed. It returns nil when another worker holds it or
// the notice has already been sent.
func (r *Repository) ClaimNotice(ctx context.Context, id kernel.ID) (*domain.Membership, error) {
	m, err := scan(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM project_members WHERE id=$1
		AND sharing_notice_pending FOR UPDATE SKIP LOCKED`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return m, database.MapError(err, "membership")
}

func (r *Repository) ids(ctx context.Context, sql string, args ...any) ([]kernel.ID, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kernel.ID
	for rows.Next() {
		var id kernel.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RolesAt implements authz.MembershipReader.
func (r *Repository) RolesAt(ctx context.Context, projectID kernel.ID, user kernel.ExternalRef, at time.Time) ([]string, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT role_key FROM project_members WHERE project_id=$1 AND user_id=$2
		AND status='ACTIVE' AND valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3)`, projectID, user, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Catalog caches the role table for a short time (roles change rarely).
type Catalog struct {
	DB  *database.DB
	TTL time.Duration

	mu     sync.Mutex
	roles  map[string]domain.Role
	loaded time.Time
}

func (c *Catalog) Roles(ctx context.Context) (map[string]domain.Role, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.roles != nil && time.Since(c.loaded) < c.TTL {
		return c.roles, nil
	}
	rows, err := c.DB.Pool.Query(ctx, `SELECT key, name, permissions, external_allowed, system FROM project_roles`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := map[string]domain.Role{}
	for rows.Next() {
		var r domain.Role
		if err := rows.Scan(&r.Key, &r.Name, &r.Permissions, &r.ExternalAllowed, &r.System); err != nil {
			return nil, err
		}
		roles[r.Key] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	c.roles, c.loaded = roles, time.Now()
	return roles, nil
}

var _ application.RoleStore = (*Catalog)(nil)

// Insert implements application.RoleStore. System is never set by the API.
func (c *Catalog) Insert(ctx context.Context, r domain.Role) error {
	_, err := c.DB.Q(ctx).Exec(ctx, `INSERT INTO project_roles (key, name, permissions, external_allowed, system)
		VALUES ($1,$2,$3,$4,false)`, r.Key, r.Name, r.Permissions, r.ExternalAllowed)
	return database.MapError(err, "role")
}

// Update implements application.RoleStore; system roles are never matched.
func (c *Catalog) Update(ctx context.Context, r domain.Role) error {
	tag, err := c.DB.Q(ctx).Exec(ctx, `UPDATE project_roles SET name=$2, permissions=$3, external_allowed=$4
		WHERE key=$1 AND NOT system`, r.Key, r.Name, r.Permissions, r.ExternalAllowed)
	if err != nil {
		return database.MapError(err, "role")
	}
	if tag.RowsAffected() == 0 {
		return kernel.Errf(kernel.CodeNotFound, "role %s not found or is a system role", r.Key)
	}
	return nil
}

// Delete implements application.RoleStore; a role that memberships hold is a conflict.
func (c *Catalog) Delete(ctx context.Context, key string) error {
	tag, err := c.DB.Q(ctx).Exec(ctx, `DELETE FROM project_roles WHERE key=$1 AND NOT system`, key)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return kernel.Errf(kernel.CodeConflict, "role %s is held by project members", key)
	}
	if err != nil {
		return database.MapError(err, "role")
	}
	if tag.RowsAffected() == 0 {
		return kernel.Errf(kernel.CodeNotFound, "role %s not found", key)
	}
	return nil
}

// Invalidate drops the cached catalog so the next read sees a committed change.
func (c *Catalog) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roles = nil
}
