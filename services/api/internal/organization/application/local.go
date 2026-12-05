package application

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// usernamePattern is the sign-in name rule for directory users created in PLM (ADR-0021, local mode).
var usernamePattern = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// relationships are the values of a directory user's relationship (the directory_users check).
var relationships = map[string]bool{"INTERNAL": true, "EXTERNAL": true, "RESEARCHER": true}

// ListLimit caps one administration list. shortcut: a list answers its first ListLimit rows and says so
// (truncated); add paging when a directory holds more rows than this.
const ListLimit = 5000

// LocalStore is the port to the directory tables for local administration (ADR-0021). Reads return inactive rows
// too, and Put inserts or updates by ID. Nothing is deleted.
type LocalStore interface {
	Organization(ctx context.Context, id kernel.ExternalRef) (organization.Organization, error)
	Department(ctx context.Context, id kernel.ExternalRef) (organization.Department, error)
	User(ctx context.Context, id kernel.ExternalRef) (organization.User, error)
	// Organizations, Departments and Users list every row, active or not, at most limit of them.
	Organizations(ctx context.Context, limit int) ([]organization.Organization, error)
	Departments(ctx context.Context, limit int) ([]organization.Department, error)
	Users(ctx context.Context, limit int) ([]organization.User, error)
	PutOrganization(ctx context.Context, o organization.Organization, now time.Time) error
	PutDepartment(ctx context.Context, d organization.Department, now time.Time) error
	PutUser(ctx context.Context, u organization.User, now time.Time) error
	// MoveDepartmentUsers sets the organization of every user of a department, after the department moved.
	MoveDepartmentUsers(ctx context.Context, deptID, orgID kernel.ExternalRef, now time.Time) error
	// UsernameTaken reports whether a row other than exceptID, in any active state, holds the username.
	UsernameTaken(ctx context.Context, username string, exceptID kernel.ExternalRef) (bool, error)
	ActiveDepartments(ctx context.Context, orgID kernel.ExternalRef) (int, error)
	ActiveUsersInOrganization(ctx context.Context, orgID kernel.ExternalRef) (int, error)
	ActiveUsersInDepartment(ctx context.Context, deptID kernel.ExternalRef) (int, error)
}

// LocalService administers the directory tables in local mode (ORG-5, ADR-0021). A change is refused unless the
// stored source is local, and each one is audited in the same transaction with its reason and the before and
// after state. Writes take the source lock, so they serialize with a change of source.
type LocalService struct {
	UoW     kernel.UnitOfWork
	Store   LocalStore
	Sources SourceStore
	Audit   kernel.Auditor
	Clock   kernel.Clock
}

// OrganizationInput is the writable part of an organization.
type OrganizationInput struct {
	Name   string
	Active bool
}

// DepartmentInput is the writable part of a department.
type DepartmentInput struct {
	OrgID  kernel.ExternalRef
	Name   string
	Active bool
}

// UserInput is the writable part of a directory user. Username is read on create only: it never changes.
type UserInput struct {
	Username     string
	DisplayName  string
	DepartmentID kernel.ExternalRef
	Relationship string
	Active       bool
}

// Organizations lists every organization, active or not. Administrators and auditors. truncated is set when
// the list is longer than ListLimit.
func (s *LocalService) Organizations(ctx context.Context, sub identity.Subject) (items []organization.Organization, truncated bool, err error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return nil, false, err
	}
	items, err = s.Store.Organizations(ctx, ListLimit+1)
	if err != nil {
		return nil, false, err
	}
	items, truncated = capList(items)
	return items, truncated, nil
}

// Departments lists every department, active or not. Administrators and auditors.
func (s *LocalService) Departments(ctx context.Context, sub identity.Subject) (items []organization.Department, truncated bool, err error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return nil, false, err
	}
	items, err = s.Store.Departments(ctx, ListLimit+1)
	if err != nil {
		return nil, false, err
	}
	items, truncated = capList(items)
	return items, truncated, nil
}

// Users lists every directory user, active or not. Administrators and auditors.
func (s *LocalService) Users(ctx context.Context, sub identity.Subject) (items []organization.User, truncated bool, err error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return nil, false, err
	}
	items, err = s.Store.Users(ctx, ListLimit+1)
	if err != nil {
		return nil, false, err
	}
	items, truncated = capList(items)
	return items, truncated, nil
}

// CreateOrganization adds an active organization with a new ID. Administrators only; audited.
func (s *LocalService) CreateOrganization(ctx context.Context, sub identity.Subject, in OrganizationInput, reason string) (organization.Organization, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.Organization{}, err
	}
	name, err := s.checks(reason, in.Name)
	if err != nil {
		return organization.Organization{}, err
	}
	o := organization.Organization{ID: newDirectoryID(), Name: name, Active: true}
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		now := s.Clock.Now()
		if err := s.Store.PutOrganization(ctx, o, now); err != nil {
			return err
		}
		return s.audit(ctx, sub, now, "directory_organization.create", string(o.ID), reason, nil, o)
	})
	return o, err
}

// UpdateOrganization changes an organization's name or active flag. An organization with active departments or
// active users is not deactivated: those are deactivated first. Administrators only; audited.
func (s *LocalService) UpdateOrganization(ctx context.Context, sub identity.Subject, id kernel.ExternalRef, in OrganizationInput, reason string) (organization.Organization, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.Organization{}, err
	}
	name, err := s.checks(reason, in.Name)
	if err != nil {
		return organization.Organization{}, err
	}
	var next organization.Organization
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		prev, err := s.Store.Organization(ctx, id)
		if err != nil {
			return err
		}
		if !in.Active && prev.Active {
			if err := s.refuseIfActiveChildren(ctx, id); err != nil {
				return err
			}
		}
		next = organization.Organization{ID: id, Name: name, Active: in.Active}
		now := s.Clock.Now()
		if err := s.Store.PutOrganization(ctx, next, now); err != nil {
			return err
		}
		return s.audit(ctx, sub, now, "directory_organization.update", string(id), reason, prev, next)
	})
	return next, err
}

// CreateDepartment adds an active department of an active organization. Administrators only; audited.
func (s *LocalService) CreateDepartment(ctx context.Context, sub identity.Subject, in DepartmentInput, reason string) (organization.Department, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.Department{}, err
	}
	name, err := s.checks(reason, in.Name)
	if err != nil {
		return organization.Department{}, err
	}
	d := organization.Department{ID: newDirectoryID(), OrgID: in.OrgID, Name: name, Active: true}
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		if err := s.requireOrganization(ctx, in.OrgID, true); err != nil {
			return err
		}
		now := s.Clock.Now()
		if err := s.Store.PutDepartment(ctx, d, now); err != nil {
			return err
		}
		return s.audit(ctx, sub, now, "directory_department.create", string(d.ID), reason, nil, d)
	})
	return d, err
}

// UpdateDepartment changes a department. Moving it to another organization moves its users with it. A department
// with active users is not deactivated. Administrators only; audited.
func (s *LocalService) UpdateDepartment(ctx context.Context, sub identity.Subject, id kernel.ExternalRef, in DepartmentInput, reason string) (organization.Department, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.Department{}, err
	}
	name, err := s.checks(reason, in.Name)
	if err != nil {
		return organization.Department{}, err
	}
	var next organization.Department
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		prev, err := s.Store.Department(ctx, id)
		if err != nil {
			return err
		}
		if err := s.requireOrganization(ctx, in.OrgID, in.Active); err != nil {
			return err
		}
		if !in.Active && prev.Active {
			n, err := s.Store.ActiveUsersInDepartment(ctx, id)
			if err != nil {
				return err
			}
			if n > 0 {
				return kernel.Errf(kernel.CodeConflict, "department %s still has %d active users: deactivate or move them first", id, n)
			}
		}
		next = organization.Department{ID: id, OrgID: in.OrgID, Name: name, Active: in.Active}
		now := s.Clock.Now()
		if err := s.Store.PutDepartment(ctx, next, now); err != nil {
			return err
		}
		if prev.OrgID != next.OrgID {
			if err := s.Store.MoveDepartmentUsers(ctx, id, next.OrgID, now); err != nil {
				return err
			}
		}
		return s.audit(ctx, sub, now, "directory_department.update", string(id), reason, prev, next)
	})
	return next, err
}

// CreateUser adds an active directory user in a department. The username is new: no row, active or not, may hold
// it. Administrators only; audited.
func (s *LocalService) CreateUser(ctx context.Context, sub identity.Subject, in UserInput, reason string) (organization.User, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.User{}, err
	}
	if !usernamePattern.MatchString(in.Username) {
		return organization.User{}, kernel.Errf(kernel.CodeValidation, "username must match %s", usernamePattern)
	}
	name, err := s.checks(reason, in.DisplayName)
	if err != nil {
		return organization.User{}, err
	}
	if !relationships[in.Relationship] {
		return organization.User{}, kernel.Errf(kernel.CodeValidation, "relationship must be INTERNAL, EXTERNAL or RESEARCHER")
	}
	u := organization.User{ID: newDirectoryID(), Username: in.Username, DisplayName: name, DepartmentID: in.DepartmentID,
		Relationship: in.Relationship, Active: true}
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		dept, err := s.requireDepartment(ctx, in.DepartmentID, true)
		if err != nil {
			return err
		}
		u.OrgID = dept.OrgID
		taken, err := s.Store.UsernameTaken(ctx, u.Username, "")
		if err != nil {
			return err
		}
		if taken {
			return kernel.Errf(kernel.CodeConflict, "username %s is already used; a username is never reused, even after deactivation", u.Username)
		}
		now := s.Clock.Now()
		if err := s.Store.PutUser(ctx, u, now); err != nil {
			return err
		}
		return s.audit(ctx, sub, now, "directory_user.create", string(u.ID), reason, nil, u)
	})
	return u, err
}

// UpdateUser changes a user's display name, department, relationship or active flag. The username is kept. The
// organization follows the department. Administrators only; audited.
func (s *LocalService) UpdateUser(ctx context.Context, sub identity.Subject, id kernel.ExternalRef, in UserInput, reason string) (organization.User, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return organization.User{}, err
	}
	name, err := s.checks(reason, in.DisplayName)
	if err != nil {
		return organization.User{}, err
	}
	if !relationships[in.Relationship] {
		return organization.User{}, kernel.Errf(kernel.CodeValidation, "relationship must be INTERNAL, EXTERNAL or RESEARCHER")
	}
	// An administrator who deactivates their own row loses administration at the next request, and in local mode
	// no API call could undo it.
	if id == sub.UserID && !in.Active {
		return organization.User{}, kernel.Errf(kernel.CodeConflict, "you cannot deactivate your own directory entry")
	}
	var next organization.User
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := s.lockLocal(ctx); err != nil {
			return err
		}
		// Re-read the actor under the lock: two administrators deactivating each other at once must not both
		// commit and leave no active administrator.
		if !in.Active {
			actor, err := s.Store.User(ctx, sub.UserID)
			if err != nil || !actor.Active {
				return kernel.Errf(kernel.CodeForbidden, "your directory entry is no longer active")
			}
		}
		prev, err := s.Store.User(ctx, id)
		if err != nil {
			return err
		}
		// An inactive user may stay in an inactive department; a change of department or an activation needs an active one.
		moved := in.DepartmentID != prev.DepartmentID
		dept, err := s.requireDepartment(ctx, in.DepartmentID, in.Active || moved)
		if err != nil {
			return err
		}
		if in.Active && !prev.Active {
			taken, err := s.Store.UsernameTaken(ctx, prev.Username, id)
			if err != nil {
				return err
			}
			if taken {
				return kernel.Errf(kernel.CodeConflict, "username %s is held by another directory entry: it cannot be reactivated", prev.Username)
			}
		}
		next = organization.User{ID: id, Username: prev.Username, DisplayName: name, OrgID: dept.OrgID,
			DepartmentID: in.DepartmentID, Relationship: in.Relationship, Active: in.Active}
		now := s.Clock.Now()
		if err := s.Store.PutUser(ctx, next, now); err != nil {
			return err
		}
		return s.audit(ctx, sub, now, "directory_user.update", string(id), reason, prev, next)
	})
	return next, err
}

// checks validates what every write shares: a reason, and a trimmed name of 1 to 200 characters. It returns the
// trimmed name.
func (s *LocalService) checks(reason, name string) (string, error) {
	if strings.TrimSpace(reason) == "" {
		return "", kernel.Errf(kernel.CodeValidation, "a directory change needs a reason")
	}
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > 200 {
		return "", kernel.Errf(kernel.CodeValidation, "name must be 1 to 200 characters")
	}
	return n, nil
}

// lockLocal takes the source lock (inside the write's transaction) and refuses unless the source is local.
func (s *LocalService) lockLocal(ctx context.Context) error {
	r, err := s.Sources.Read(ctx, true)
	if err != nil {
		return err
	}
	switch {
	case r == nil:
		return kernel.Errf(kernel.CodeConflict, "no directory source is configured: local administration needs the source set to local mode")
	case r.Mode != ModeLocal:
		return kernel.Errf(kernel.CodeConflict, "the directory is synced from LDAP: switch the source to local mode to change it here")
	}
	return nil
}

// requireOrganization checks a parent reference: the organization must exist, and be active when mustBeActive.
func (s *LocalService) requireOrganization(ctx context.Context, id kernel.ExternalRef, mustBeActive bool) error {
	if id == "" {
		return kernel.Errf(kernel.CodeValidation, "organization_id is required")
	}
	o, err := s.Store.Organization(ctx, id)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return kernel.Errf(kernel.CodeValidation, "organization %s does not exist", id)
	}
	if err != nil {
		return err
	}
	if mustBeActive && !o.Active {
		return kernel.Errf(kernel.CodeValidation, "organization %s is inactive", id)
	}
	return nil
}

// requireDepartment is requireOrganization for a department.
func (s *LocalService) requireDepartment(ctx context.Context, id kernel.ExternalRef, mustBeActive bool) (organization.Department, error) {
	if id == "" {
		return organization.Department{}, kernel.Errf(kernel.CodeValidation, "department_id is required")
	}
	d, err := s.Store.Department(ctx, id)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return organization.Department{}, kernel.Errf(kernel.CodeValidation, "department %s does not exist", id)
	}
	if err != nil {
		return organization.Department{}, err
	}
	if mustBeActive && !d.Active {
		return organization.Department{}, kernel.Errf(kernel.CodeValidation, "department %s is inactive", id)
	}
	return d, nil
}

// refuseIfActiveChildren refuses to deactivate an organization that still has active departments or users.
func (s *LocalService) refuseIfActiveChildren(ctx context.Context, id kernel.ExternalRef) error {
	depts, err := s.Store.ActiveDepartments(ctx, id)
	if err != nil {
		return err
	}
	if depts > 0 {
		return kernel.Errf(kernel.CodeConflict, "organization %s still has %d active departments: deactivate them first", id, depts)
	}
	users, err := s.Store.ActiveUsersInOrganization(ctx, id)
	if err != nil {
		return err
	}
	if users > 0 {
		return kernel.Errf(kernel.CodeConflict, "organization %s still has %d active users: deactivate or move them first", id, users)
	}
	return nil
}

func (s *LocalService) audit(ctx context.Context, sub identity.Subject, at time.Time, action, target, reason string, before, after any) error {
	return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: at, Actor: sub.Actor(), Action: action, Target: target,
		Reason: strings.TrimSpace(reason), Before: before, After: after, CorrelationID: kernel.CorrelationID(ctx)})
}

// newDirectoryID is a new ID for a directory row created in PLM.
func newDirectoryID() kernel.ExternalRef { return kernel.ExternalRef(kernel.NewID().String()) }

// capList keeps the first ListLimit rows and reports whether there were more.
func capList[T any](items []T) ([]T, bool) {
	if len(items) > ListLimit {
		return items[:ListLimit], true
	}
	return items, false
}
