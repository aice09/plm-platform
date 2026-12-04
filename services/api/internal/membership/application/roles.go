package application

import (
	"context"
	"regexp"
	"slices"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/membership/domain"
)

// RoleStore is the write side of the project role catalog. Invalidate drops any
// cached catalog; the service calls it after every committed change.
type RoleStore interface {
	Insert(ctx context.Context, r domain.Role) error
	// Update changes name, permissions and external_allowed of a non-system role.
	Update(ctx context.Context, r domain.Role) error
	// Delete removes a non-system role; it fails with a conflict while memberships hold it.
	Delete(ctx context.Context, key string) error
	Invalidate()
}

// RoleInput is the editable part of a role.
type RoleInput struct {
	Key             string   `json:"key"`
	Name            string   `json:"name"`
	Permissions     []string `json:"permissions"`
	ExternalAllowed bool     `json:"external_allowed"`
}

var roleKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

func validateRole(in RoleInput, reason string) error {
	if !roleKeyRE.MatchString(in.Key) {
		return kernel.Errf(kernel.CodeValidation, "role key must match %s", roleKeyRE)
	}
	if in.Name == "" || len(in.Name) > 100 {
		return kernel.Errf(kernel.CodeValidation, "role name must be 1 to 100 characters")
	}
	if len(in.Permissions) == 0 {
		return kernel.Errf(kernel.CodeValidation, "a role needs at least one permission")
	}
	for _, p := range in.Permissions {
		if !slices.Contains(authz.AllPermissions, authz.Permission(p)) {
			return kernel.Errf(kernel.CodeValidation, "unknown permission %q", p)
		}
	}
	if in.ExternalAllowed {
		for _, p := range in.Permissions {
			if !slices.Contains(authz.ExternalPermissions, authz.Permission(p)) {
				return kernel.Errf(kernel.CodeValidation, "external-allowed role cannot carry %q (allowed: %v)", p, authz.ExternalPermissions)
			}
		}
	}
	if reason == "" {
		return kernel.Errf(kernel.CodeValidation, "a role change needs a reason")
	}
	return nil
}

// CreateRole adds a configurable project role. Administrators only; audited.
func (s *Service) CreateRole(ctx context.Context, sub identity.Subject, in RoleInput, reason string) (domain.Role, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return domain.Role{}, err
	}
	if err := validateRole(in, reason); err != nil {
		return domain.Role{}, err
	}
	r := domain.Role{Key: in.Key, Name: in.Name, Permissions: slices.Clone(in.Permissions), ExternalAllowed: in.ExternalAllowed}
	err := s.roleChange(ctx, sub, "role.create", reason, nil, r, func(ctx context.Context) error {
		return s.RoleWrites.Insert(ctx, r)
	})
	return r, err
}

// UpdateRole changes a configurable role. System roles cannot be changed: their
// permissions are the platform's fixed definitions (spec §20, role escalation).
func (s *Service) UpdateRole(ctx context.Context, sub identity.Subject, key string, in RoleInput, reason string) (domain.Role, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return domain.Role{}, err
	}
	in.Key = key
	if err := validateRole(in, reason); err != nil {
		return domain.Role{}, err
	}
	prev, err := s.existingRole(ctx, key)
	if err != nil {
		return domain.Role{}, err
	}
	if prev.System {
		return domain.Role{}, kernel.Errf(kernel.CodeForbidden, "system role %s cannot be changed", key)
	}
	r := domain.Role{Key: key, Name: in.Name, Permissions: slices.Clone(in.Permissions), ExternalAllowed: in.ExternalAllowed}
	err = s.roleChange(ctx, sub, "role.update", reason, prev, r, func(ctx context.Context) error {
		return s.RoleWrites.Update(ctx, r)
	})
	return r, err
}

// DeleteRole removes a configurable role no membership holds. System roles cannot be deleted.
func (s *Service) DeleteRole(ctx context.Context, sub identity.Subject, key, reason string) error {
	if err := authz.CanAdminister(sub); err != nil {
		return err
	}
	if reason == "" {
		return kernel.Errf(kernel.CodeValidation, "a role change needs a reason")
	}
	prev, err := s.existingRole(ctx, key)
	if err != nil {
		return err
	}
	if prev.System {
		return kernel.Errf(kernel.CodeForbidden, "system role %s cannot be deleted", key)
	}
	return s.roleChange(ctx, sub, "role.delete", reason, prev, nil, func(ctx context.Context) error {
		return s.RoleWrites.Delete(ctx, key)
	})
}

func (s *Service) existingRole(ctx context.Context, key string) (domain.Role, error) {
	roles, err := s.Catalog.Roles(ctx)
	if err != nil {
		return domain.Role{}, err
	}
	r, found := roles[key]
	if !found {
		return domain.Role{}, kernel.Errf(kernel.CodeNotFound, "role %s not found", key)
	}
	return r, nil
}

// roleChange runs one catalog write and its audit entry in one transaction, then drops the cache.
func (s *Service) roleChange(ctx context.Context, sub identity.Subject, action, reason string, before, after any,
	write func(ctx context.Context) error) error {
	m := kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: m.Now, Actor: m.Actor, Action: action,
			Target: "role:" + roleKey(before, after), Reason: reason, Before: before, After: after, CorrelationID: m.CorrelationID})
	})
	s.RoleWrites.Invalidate()
	return err
}

func roleKey(before, after any) string {
	if r, ok := after.(domain.Role); ok {
		return r.Key
	}
	if r, ok := before.(domain.Role); ok {
		return r.Key
	}
	return ""
}
