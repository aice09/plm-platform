// Package application holds the organization owner use cases (ADR-0020). Owners are recorded and audited
// here; the participation and governance services read the active owner to enforce SEC-9.
package application

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// Owner is the recorded owner of one organization.
type Owner struct {
	OrgID  kernel.ExternalRef `json:"organization_id"`
	UserID kernel.ExternalRef `json:"user_id"`
	SetBy  kernel.Actor       `json:"set_by"`
	SetAt  time.Time          `json:"set_at"`
	Reason string             `json:"reason"`
}

// Store is the write side of organization_owners. Get reads without a lock. Put and Delete lock only
// the organization's own row; they return the owner that the change replaces (nil when there was none).
type Store interface {
	Get(ctx context.Context, orgID kernel.ExternalRef) (Owner, error)
	Put(ctx context.Context, o Owner) (before *Owner, err error)
	Delete(ctx context.Context, orgID kernel.ExternalRef) (before Owner, err error)
}

// Service administers organization owners. Every change is audited in the same transaction.
type Service struct {
	UoW       kernel.UnitOfWork
	Store     Store
	Directory organization.Directory
	Audit     kernel.Auditor
	Clock     kernel.Clock
}

// Get returns the recorded owner of an organization. Administrators only.
func (s *Service) Get(ctx context.Context, sub identity.Subject, orgID kernel.ExternalRef) (Owner, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return Owner{}, err
	}
	return s.Store.Get(ctx, orgID)
}

// Set records userID as the owner of an organization, replacing any owner. The user must be an active
// member of that organization. Administrators only; audited.
func (s *Service) Set(ctx context.Context, sub identity.Subject, orgID, userID kernel.ExternalRef, reason string) (Owner, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return Owner{}, err
	}
	if reason == "" {
		return Owner{}, kernel.Errf(kernel.CodeValidation, "an owner change needs a reason")
	}
	if userID == "" {
		return Owner{}, kernel.Errf(kernel.CodeValidation, "user_id is required")
	}
	if _, err := s.Directory.Organization(ctx, orgID); err != nil {
		return Owner{}, err
	}
	u, err := s.Directory.User(ctx, userID)
	if err != nil {
		return Owner{}, err
	}
	if !u.Active || u.OrgID != orgID {
		return Owner{}, kernel.Errf(kernel.CodeValidation, "user %s is not an active member of organization %s", userID, orgID)
	}
	o := Owner{OrgID: orgID, UserID: userID, SetBy: sub.Actor(), SetAt: s.Clock.Now(), Reason: reason}
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		before, err := s.Store.Put(ctx, o)
		if err != nil {
			return err
		}
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: o.SetAt, Actor: sub.Actor(), Action: "org_owner.set",
			Target: string(orgID), Reason: reason, Before: before, After: o, CorrelationID: kernel.CorrelationID(ctx)})
	})
	return o, err
}

// Clear removes the owner of an organization. Administrators only; audited.
func (s *Service) Clear(ctx context.Context, sub identity.Subject, orgID kernel.ExternalRef, reason string) error {
	if err := authz.CanAdminister(sub); err != nil {
		return err
	}
	if reason == "" {
		return kernel.Errf(kernel.CodeValidation, "an owner change needs a reason")
	}
	return s.UoW.Do(ctx, func(ctx context.Context) error {
		before, err := s.Store.Delete(ctx, orgID)
		if err != nil {
			return err
		}
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: s.Clock.Now(), Actor: sub.Actor(), Action: "org_owner.clear",
			Target: string(orgID), Reason: reason, Before: before, CorrelationID: kernel.CorrelationID(ctx)})
	})
}

// ActiveOwner returns the owner of an organization when that owner still counts: the organization
// exists and is active, and the owner's account is active and belongs to it. Otherwise ok is false
// (no owner). Used by the SEC-9 checks; it takes no row lock.
func (s *Service) ActiveOwner(ctx context.Context, orgID kernel.ExternalRef) (o Owner, ok bool, err error) {
	o, err = s.Store.Get(ctx, orgID)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return Owner{}, false, nil
	}
	if err != nil {
		return Owner{}, false, err
	}
	org, err := s.Directory.Organization(ctx, orgID)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return Owner{}, false, nil
	}
	if err != nil {
		return Owner{}, false, err
	}
	if !org.Active {
		return Owner{}, false, nil
	}
	u, err := s.Directory.User(ctx, o.UserID)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return Owner{}, false, nil
	}
	if err != nil {
		return Owner{}, false, err
	}
	if !u.Active || u.OrgID != orgID {
		return Owner{}, false, nil
	}
	return o, true, nil
}
