// Package application holds Governance use cases: opening approvals, deciding
// them under separation of duties and executing the approved change exactly
// once, in the same transaction as the decision.
package application

import (
	"context"
	"fmt"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

type Repository interface {
	Create(ctx context.Context, a *domain.Approval) error
	Save(ctx context.Context, a *domain.Approval, expectedVersion int64) error
	Get(ctx context.Context, id kernel.ID) (*domain.Approval, error)
	List(ctx context.Context, f ListFilter) (kernel.Page[domain.Approval], error)
	// PendingFor reports an open approval of kind on the project, if any.
	PendingFor(ctx context.Context, projectID kernel.ID, kind domain.Kind) (*domain.Approval, error)
}

type ListFilter struct {
	ProjectID *kernel.ID
	Status    string
	Cursor    string
	Limit     int
}

// ProjectFacts gives governance what it needs about a project for SoD and visibility.
type ProjectFacts interface {
	InitiatorOf(ctx context.Context, projectID kernel.ID) (kernel.ExternalRef, error)
	CanRead(ctx context.Context, sub identity.Subject, projectID kernel.ID) (bool, error)
}

// Executor applies an approved (or rejected) change in the current transaction.
type Executor interface {
	ExecuteApproval(ctx context.Context, a *domain.Approval, m kernel.Meta) error
	RejectApproval(ctx context.Context, a *domain.Approval, m kernel.Meta) error
}

// Policy returns the platform role required to decide an approval of a kind.
// shortcut: one decision step per kind; multi-step matrices (spec §11.6) are backlog GOV-2.
type Policy func(kind domain.Kind) string

func DefaultPolicy(domain.Kind) string { return identity.RoleApprover }

type Service struct {
	UoW       kernel.UnitOfWork
	Repo      Repository
	Projects  ProjectFacts
	Executors map[string]Executor // by kind prefix: "project", "membership"
	Policy    Policy
	Clock     kernel.Clock
}

func (s *Service) meta(ctx context.Context, sub identity.Subject, reason string) kernel.Meta {
	return kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
}

// Open creates a pending approval; callers have already authorized the request.
// At most one pending approval per project and kind, except parallel kinds.
func (s *Service) Open(ctx context.Context, projectID kernel.ID, kind domain.Kind, payload map[string]any, m kernel.Meta) (*domain.Approval, error) {
	// Requests that are independent per person or department may run in parallel (see migration 0003).
	parallel := kind == domain.KindExternalAccess || kind == domain.KindCrossOrgParticipation
	if existing, err := s.Repo.PendingFor(ctx, projectID, kind); err != nil {
		return nil, err
	} else if existing != nil && !parallel {
		return nil, kernel.Errf(kernel.CodeConflict, "an approval of kind %s is already pending (%s)", kind, existing.ID)
	}
	if kind == domain.KindCrossOrgParticipation {
		dup, err := s.pendingForDepartment(ctx, projectID, kind, payload["department_id"])
		if err != nil {
			return nil, err
		}
		if dup != nil {
			return nil, kernel.Errf(kernel.CodeConflict, "a request for this department is already pending (%s)", dup.ID)
		}
	}
	a, err := domain.Request(projectID, kind, payload, s.Policy(kind), m)
	if err != nil {
		return nil, err
	}
	return a, s.Repo.Create(ctx, a)
}

// pendingForDepartment finds a pending approval of kind on the project whose payload
// names the same department. The repository filters by project and status only, so
// this pages through the project's pending approvals.
func (s *Service) pendingForDepartment(ctx context.Context, projectID kernel.ID, kind domain.Kind, dept any) (*domain.Approval, error) {
	// Payload values are typed ExternalRef in memory and plain strings once stored; compare as text.
	want := fmt.Sprint(dept)
	f := ListFilter{ProjectID: &projectID, Status: string(domain.Pending), Limit: 200}
	for {
		page, err := s.Repo.List(ctx, f)
		if err != nil {
			return nil, err
		}
		for i := range page.Items {
			a := &page.Items[i]
			if a.Kind == kind && fmt.Sprint(a.Payload["department_id"]) == want {
				return a, nil
			}
		}
		if page.NextCursor == "" {
			return nil, nil
		}
		f.Cursor = page.NextCursor
	}
}

func (s *Service) executor(k domain.Kind) (Executor, error) {
	for prefix, e := range s.Executors {
		if len(k) > len(prefix) && string(k[:len(prefix)]) == prefix && k[len(prefix)] == '.' {
			return e, nil
		}
	}
	return nil, kernel.Errf(kernel.CodeValidation, "no executor for %s", k)
}

// Decide approves or rejects. On approval the change is applied in the same
// transaction; if it can no longer be applied, nothing is recorded.
func (s *Service) Decide(ctx context.Context, sub identity.Subject, id kernel.ID, approve bool, reason string) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		a, err := s.Repo.Get(ctx, id)
		if err != nil {
			return err
		}
		initiator, err := s.Projects.InitiatorOf(ctx, a.ProjectID)
		if err != nil {
			return err
		}
		if err := authz.CanDecideApproval(sub, a.RequiredRole, a.RequestedBy, initiator); err != nil {
			return err
		}
		before := a.Version
		m := s.meta(ctx, sub, reason)
		if err := a.Decide(approve, m); err != nil {
			return err
		}
		ex, err := s.executor(a.Kind)
		if err != nil {
			return err
		}
		m.ApprovalRef = a.ID.String()
		if approve {
			if err := ex.ExecuteApproval(ctx, a, m); err != nil {
				return err
			}
			if err := a.MarkExecuted(m); err != nil {
				return err
			}
		} else if err := ex.RejectApproval(ctx, a, m); err != nil {
			return err
		}
		out = a
		return s.Repo.Save(ctx, a, before)
	})
	return out, err
}

// Cancel withdraws a pending approval; only its requester may.
func (s *Service) Cancel(ctx context.Context, sub identity.Subject, id kernel.ID, reason string) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		a, err := s.Repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if a.RequestedBy != sub.UserID {
			return kernel.Errf(kernel.CodeForbidden, "only the requester may cancel")
		}
		before := a.Version
		if err := a.Cancel(s.meta(ctx, sub, reason)); err != nil {
			return err
		}
		out = a
		return s.Repo.Save(ctx, a, before)
	})
	return out, err
}

// CancelPending withdraws the open approval of kind on the project, if there is one.
// Unlike Cancel it has no requester check: the project's own change (withdraw or
// return) has made the request moot. It runs in the caller's unit of work.
func (s *Service) CancelPending(ctx context.Context, projectID kernel.ID, kind domain.Kind, m kernel.Meta) error {
	a, err := s.Repo.PendingFor(ctx, projectID, kind)
	if err != nil || a == nil {
		return err
	}
	before := a.Version
	if err := a.Cancel(m); err != nil {
		return err
	}
	return s.Repo.Save(ctx, a, before)
}

// Get returns an approval visible to the caller (approvers, or readers of its project).
func (s *Service) Get(ctx context.Context, sub identity.Subject, id kernel.ID) (*domain.Approval, error) {
	a, err := s.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if sub.HasRole(a.RequiredRole) || sub.HasRole(identity.RoleAuditor) {
		return a, nil
	}
	ok, err := s.Projects.CanRead(ctx, sub, a.ProjectID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, kernel.Errf(kernel.CodeNotFound, "approval not found")
	}
	return a, nil
}

// List: approvers and auditors see the queue; others must filter by a project they can read.
func (s *Service) List(ctx context.Context, sub identity.Subject, f ListFilter) (kernel.Page[domain.Approval], error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if !sub.HasRole(identity.RoleApprover) && !sub.HasRole(identity.RoleAuditor) {
		if f.ProjectID == nil {
			return kernel.Page[domain.Approval]{}, kernel.Errf(kernel.CodeForbidden, "filter by a project you can read")
		}
		ok, err := s.Projects.CanRead(ctx, sub, *f.ProjectID)
		if err != nil {
			return kernel.Page[domain.Approval]{}, err
		}
		if !ok {
			return kernel.Page[domain.Approval]{}, kernel.Errf(kernel.CodeNotFound, "project not found")
		}
	}
	return s.Repo.List(ctx, f)
}
