package postgres

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// Local implements application.LocalStore over the directory_* tables (ADR-0021, local mode).
type Local struct {
	DB *database.DB
}

var _ application.LocalStore = (*Local)(nil)

func (l *Local) Organization(ctx context.Context, id kernel.ExternalRef) (organization.Organization, error) {
	var o organization.Organization
	var oid string
	err := l.DB.Q(ctx).QueryRow(ctx, `SELECT id, name, active FROM directory_organizations WHERE id = $1`,
		string(id)).Scan(&oid, &o.Name, &o.Active)
	if err != nil {
		return organization.Organization{}, database.MapError(err, "organization")
	}
	o.ID = kernel.ExternalRef(oid)
	return o, nil
}

func (l *Local) Department(ctx context.Context, id kernel.ExternalRef) (organization.Department, error) {
	var d organization.Department
	var did, org string
	err := l.DB.Q(ctx).QueryRow(ctx, `SELECT id, organization_id, name, active FROM directory_departments WHERE id = $1`,
		string(id)).Scan(&did, &org, &d.Name, &d.Active)
	if err != nil {
		return organization.Department{}, database.MapError(err, "department")
	}
	d.ID, d.OrgID = kernel.ExternalRef(did), kernel.ExternalRef(org)
	return d, nil
}

func (l *Local) User(ctx context.Context, id kernel.ExternalRef) (organization.User, error) {
	return l.scanOneUser(ctx, `SELECT id, username, display_name, organization_id, department_id, relationship, active
		FROM directory_users WHERE id = $1`, string(id))
}

func (l *Local) scanOneUser(ctx context.Context, query string, arg string) (organization.User, error) {
	var u organization.User
	var id, org, dept string
	err := l.DB.Q(ctx).QueryRow(ctx, query, arg).Scan(&id, &u.Username, &u.DisplayName, &org, &dept, &u.Relationship, &u.Active)
	if err != nil {
		return organization.User{}, database.MapError(err, "user")
	}
	u.ID, u.OrgID, u.DepartmentID = kernel.ExternalRef(id), kernel.ExternalRef(org), kernel.ExternalRef(dept)
	return u, nil
}

func (l *Local) Organizations(ctx context.Context, limit int) ([]organization.Organization, error) {
	rows, err := l.DB.Q(ctx).Query(ctx, `SELECT id, name, active FROM directory_organizations ORDER BY name, id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.Organization{}
	for rows.Next() {
		var o organization.Organization
		var id string
		if err := rows.Scan(&id, &o.Name, &o.Active); err != nil {
			return nil, err
		}
		o.ID = kernel.ExternalRef(id)
		out = append(out, o)
	}
	return out, rows.Err()
}

func (l *Local) Departments(ctx context.Context, limit int) ([]organization.Department, error) {
	rows, err := l.DB.Q(ctx).Query(ctx, `SELECT id, organization_id, name, active FROM directory_departments
		ORDER BY name, id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.Department{}
	for rows.Next() {
		var d organization.Department
		var id, org string
		if err := rows.Scan(&id, &org, &d.Name, &d.Active); err != nil {
			return nil, err
		}
		d.ID, d.OrgID = kernel.ExternalRef(id), kernel.ExternalRef(org)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (l *Local) Users(ctx context.Context, limit int) ([]organization.User, error) {
	rows, err := l.DB.Q(ctx).Query(ctx, `SELECT id, username, display_name, organization_id, department_id, relationship, active
		FROM directory_users ORDER BY username, id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.User{}
	for rows.Next() {
		var u organization.User
		var id, org, dept string
		if err := rows.Scan(&id, &u.Username, &u.DisplayName, &org, &dept, &u.Relationship, &u.Active); err != nil {
			return nil, err
		}
		u.ID, u.OrgID, u.DepartmentID = kernel.ExternalRef(id), kernel.ExternalRef(org), kernel.ExternalRef(dept)
		out = append(out, u)
	}
	return out, rows.Err()
}

// PutOrganization inserts or updates an organization by ID. The row is never deleted.
func (l *Local) PutOrganization(ctx context.Context, o organization.Organization, now time.Time) error {
	_, err := l.DB.Q(ctx).Exec(ctx, `INSERT INTO directory_organizations (id, name, active, updated_at, seen_at)
		VALUES ($1, $2, $3, $4, $4)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, active = EXCLUDED.active, updated_at = EXCLUDED.updated_at`,
		string(o.ID), o.Name, o.Active, now)
	return database.MapError(err, "organization")
}

// PutDepartment inserts or updates a department by ID.
func (l *Local) PutDepartment(ctx context.Context, d organization.Department, now time.Time) error {
	_, err := l.DB.Q(ctx).Exec(ctx, `INSERT INTO directory_departments (id, organization_id, name, active, updated_at, seen_at)
		VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT (id) DO UPDATE SET organization_id = EXCLUDED.organization_id, name = EXCLUDED.name,
			active = EXCLUDED.active, updated_at = EXCLUDED.updated_at`,
		string(d.ID), string(d.OrgID), d.Name, d.Active, now)
	return database.MapError(err, "department")
}

// PutUser inserts or updates a user by ID. The username is set on insert only: it never changes.
func (l *Local) PutUser(ctx context.Context, u organization.User, now time.Time) error {
	_, err := l.DB.Q(ctx).Exec(ctx, `INSERT INTO directory_users (id, username, display_name, organization_id, department_id,
			relationship, active, updated_at, seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
		ON CONFLICT (id) DO UPDATE SET display_name = EXCLUDED.display_name, organization_id = EXCLUDED.organization_id,
			department_id = EXCLUDED.department_id, relationship = EXCLUDED.relationship, active = EXCLUDED.active,
			updated_at = EXCLUDED.updated_at`,
		string(u.ID), u.Username, u.DisplayName, string(u.OrgID), string(u.DepartmentID), u.Relationship, u.Active, now)
	return database.MapError(err, "user")
}

func (l *Local) MoveDepartmentUsers(ctx context.Context, deptID, orgID kernel.ExternalRef, now time.Time) error {
	_, err := l.DB.Q(ctx).Exec(ctx, `UPDATE directory_users SET organization_id = $2, updated_at = $3 WHERE department_id = $1`,
		string(deptID), string(orgID), now)
	return database.MapError(err, "user")
}

func (l *Local) UsernameTaken(ctx context.Context, username string, exceptID kernel.ExternalRef) (bool, error) {
	var taken bool
	err := l.DB.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM directory_users WHERE username = $1 AND id <> $2)`,
		username, string(exceptID)).Scan(&taken)
	return taken, err
}

func (l *Local) ActiveDepartments(ctx context.Context, orgID kernel.ExternalRef) (int, error) {
	return l.count(ctx, `SELECT count(*) FROM directory_departments WHERE organization_id = $1 AND active`, string(orgID))
}

func (l *Local) ActiveUsersInOrganization(ctx context.Context, orgID kernel.ExternalRef) (int, error) {
	return l.count(ctx, `SELECT count(*) FROM directory_users WHERE organization_id = $1 AND active`, string(orgID))
}

func (l *Local) ActiveUsersInDepartment(ctx context.Context, deptID kernel.ExternalRef) (int, error) {
	return l.count(ctx, `SELECT count(*) FROM directory_users WHERE department_id = $1 AND active`, string(deptID))
}

func (l *Local) count(ctx context.Context, query, arg string) (int, error) {
	var n int
	err := l.DB.Q(ctx).QueryRow(ctx, query, arg).Scan(&n)
	return n, err
}
