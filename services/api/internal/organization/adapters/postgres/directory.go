package postgres

import (
	"context"
	"strings"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// Directory implements organization.Directory over the directory_* tables (ADR-0021), the read model once a
// sync has succeeded. An inactive organization or department answers not_found, as the directory does for an
// entry that is gone: this keeps ORG-2 reconciliation raising drift for a dissolved department. A user looked up
// by ID or username is returned with its active flag, as the directory returns a locked account, and every
// caller refuses an inactive user; searches and lists keep active users only.
type Directory struct {
	DB *database.DB
}

var _ organization.Directory = (*Directory)(nil)

const selectUsers = `SELECT id, username, display_name, organization_id, department_id, relationship, active
	FROM directory_users`

func scanUser(row interface{ Scan(...any) error }) (organization.User, error) {
	var u organization.User
	var id, org, dept string
	if err := row.Scan(&id, &u.Username, &u.DisplayName, &org, &dept, &u.Relationship, &u.Active); err != nil {
		return organization.User{}, err
	}
	u.ID, u.OrgID, u.DepartmentID = kernel.ExternalRef(id), kernel.ExternalRef(org), kernel.ExternalRef(dept)
	return u, nil
}

func (d *Directory) oneUser(ctx context.Context, where string, arg string) (organization.User, error) {
	// An inactive row may share its username with an active one (a reused sign-in name): the active row wins.
	row := d.DB.Q(ctx).QueryRow(ctx, selectUsers+" WHERE "+where+" ORDER BY active DESC, updated_at DESC LIMIT 1", arg)
	u, err := scanUser(row)
	if err != nil {
		return organization.User{}, database.MapError(err, "user")
	}
	return u, nil
}

func (d *Directory) User(ctx context.Context, id kernel.ExternalRef) (organization.User, error) {
	return d.oneUser(ctx, "id = $1", string(id))
}

func (d *Directory) UserByUsername(ctx context.Context, username string) (organization.User, error) {
	return d.oneUser(ctx, "username = $1", username)
}

// likeEscape makes q a literal substring: the LIKE wildcards and the escape character are escaped.
var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace

// SearchUsers matches a substring of the username or the display name, case-insensitively, like the LDAP search
// on uid and cn (the display name here is the source's displayName, or cn when that is empty). A non-empty orgID
// keeps that organization's users. Results are ordered by username and capped at limit.
func (d *Directory) SearchUsers(ctx context.Context, query string, orgID kernel.ExternalRef, limit int) ([]organization.User, error) {
	pattern := "%" + likeEscape(query) + "%"
	rows, err := d.DB.Q(ctx).Query(ctx, selectUsers+` WHERE active
		AND (username ILIKE $1 ESCAPE '\' OR display_name ILIKE $1 ESCAPE '\')
		AND ($2 = '' OR organization_id = $2)
		ORDER BY username LIMIT $3`, pattern, string(orgID), limit)
	if err != nil {
		return nil, database.MapError(err, "directory search")
	}
	defer rows.Close()
	out := []organization.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AllUsers lists the active users. Only the sync reads the source, so nothing calls this on the tables; it
// exists to satisfy the port.
func (d *Directory) AllUsers(ctx context.Context) ([]organization.User, error) {
	rows, err := d.DB.Q(ctx).Query(ctx, selectUsers+" WHERE active ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *Directory) Organization(ctx context.Context, id kernel.ExternalRef) (organization.Organization, error) {
	var o organization.Organization
	var oid string
	err := d.DB.Q(ctx).QueryRow(ctx, `SELECT id, name FROM directory_organizations WHERE id = $1 AND active`,
		string(id)).Scan(&oid, &o.Name)
	if err != nil {
		return organization.Organization{}, database.MapError(err, "organization")
	}
	o.ID, o.Active = kernel.ExternalRef(oid), true
	return o, nil
}

func (d *Directory) Organizations(ctx context.Context) ([]organization.Organization, error) {
	rows, err := d.DB.Q(ctx).Query(ctx, `SELECT id, name FROM directory_organizations WHERE active ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.Organization{}
	for rows.Next() {
		var o organization.Organization
		var id string
		if err := rows.Scan(&id, &o.Name); err != nil {
			return nil, err
		}
		o.ID, o.Active = kernel.ExternalRef(id), true
		out = append(out, o)
	}
	return out, rows.Err()
}

func (d *Directory) Department(ctx context.Context, id kernel.ExternalRef) (organization.Department, error) {
	var x organization.Department
	var did, org string
	err := d.DB.Q(ctx).QueryRow(ctx, `SELECT id, organization_id, name FROM directory_departments
		WHERE id = $1 AND active`, string(id)).Scan(&did, &org, &x.Name)
	if err != nil {
		return organization.Department{}, database.MapError(err, "department")
	}
	x.ID, x.OrgID, x.Active = kernel.ExternalRef(did), kernel.ExternalRef(org), true
	return x, nil
}

// Departments lists the active departments of an active organization. An unknown organization is not_found, as
// the directory answers.
func (d *Directory) Departments(ctx context.Context, orgID kernel.ExternalRef) ([]organization.Department, error) {
	if _, err := d.Organization(ctx, orgID); err != nil {
		return nil, err
	}
	rows, err := d.DB.Q(ctx).Query(ctx, `SELECT id, organization_id, name FROM directory_departments
		WHERE organization_id = $1 AND active ORDER BY name, id`, string(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []organization.Department{}
	for rows.Next() {
		var x organization.Department
		var id, org string
		if err := rows.Scan(&id, &org, &x.Name); err != nil {
			return nil, err
		}
		x.ID, x.OrgID, x.Active = kernel.ExternalRef(id), kernel.ExternalRef(org), true
		out = append(out, x)
	}
	return out, rows.Err()
}

// Changes returns no changes. The sync is the change feed for the tables, so ORG-3 (event-driven sync) is not
// needed for them; the source's own change feed is only read by the Talaan adapter.
func (d *Directory) Changes(_ context.Context, after uint64, _ int) ([]organization.Change, uint64, error) {
	return nil, after, nil
}

// HasSucceeded reports whether a sync has succeeded, which is when the tables start answering reads.
func (d *Directory) HasSucceeded(ctx context.Context) (bool, error) {
	var ok bool
	err := d.DB.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM directory_sync_runs WHERE status = 'SUCCEEDED')`).Scan(&ok)
	return ok, err
}
