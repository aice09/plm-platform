// Package application holds Department Participation use cases: joining and
// leaving a project, and the approval executor for cross-organization joins.
package application

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/participation/domain"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

type Repository interface {
	Create(ctx context.Context, p *domain.Participation) error
	Save(ctx context.Context, p *domain.Participation, expectedVersion int64) error
	// Open returns the participation of dept that has not ended at instant at, or nil.
	Open(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, at time.Time) (*domain.Participation, error)
	// Overlaps reports whether dept already participates in a period overlapping [from, until).
	Overlaps(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, from time.Time, until *time.Time) (bool, error)
	// List returns the participations effective at instant at, oldest first.
	List(ctx context.Context, projectID kernel.ID, at time.Time) ([]domain.Participation, error)
}

// ProjectReader is the narrow view of projects participation needs.
type ProjectReader interface {
	Get(ctx context.Context, id kernel.ID) (*pdomain.Project, error)
}

type ApprovalOpener interface {
	Open(ctx context.Context, projectID kernel.ID, kind gdomain.Kind, payload map[string]any, m kernel.Meta) (*gdomain.Approval, error)
}

// OwnerDirectory gives participation the active owner of an organization (ADR-0020). It returns the owner's
// user ID; ok is false when the organization has no owner that still counts.
type OwnerDirectory interface {
	ActiveOwnerID(ctx context.Context, orgID kernel.ExternalRef) (owner kernel.ExternalRef, ok bool, err error)
}

type Service struct {
	UoW       kernel.UnitOfWork
	Repo      Repository
	Projects  ProjectReader
	Directory organization.Directory
	Authz     *authz.Authorizer
	Approvals ApprovalOpener
	Owners    OwnerDirectory
	Clock     kernel.Clock
}

// JoinInput is a request to add a department to a project.
type JoinInput struct {
	DepartmentID kernel.ExternalRef
	Purpose      string
	ValidFrom    *time.Time
	ValidUntil   *time.Time
}

// JoinResult is either the participation or, for a cross-organization department, a pending approval.
type JoinResult struct {
	Participation *domain.Participation `json:"participation,omitempty"`
	Approval      *gdomain.Approval     `json:"approval,omitempty"`
}

// project loads the project and checks the caller holds perm on it. A project the
// caller cannot read is reported as not found, never as forbidden.
func (s *Service) project(ctx context.Context, sub identity.Subject, id kernel.ID, perm authz.Permission) (pdomain.State, error) {
	p, err := s.Projects.Get(ctx, id)
	if err != nil {
		return pdomain.State{}, err
	}
	st := p.State()
	perms, err := s.Authz.Permissions(ctx, sub, st)
	if err != nil {
		return pdomain.State{}, err
	}
	if !perms[authz.ProjectRead] {
		return pdomain.State{}, kernel.Errf(kernel.CodeNotFound, "project not found")
	}
	if !perms[perm] {
		return pdomain.State{}, kernel.Errf(kernel.CodeForbidden, "%s is not allowed on this project", perm)
	}
	return st, nil
}

func (s *Service) meta(ctx context.Context, sub identity.Subject, reason string) kernel.Meta {
	return kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
}

// Join adds a department to a project. Same-organization departments join at
// once; a department from another organization waits for a participation.cross_org approval.
func (s *Service) Join(ctx context.Context, sub identity.Subject, projectID kernel.ID, in JoinInput) (JoinResult, error) {
	if in.DepartmentID == "" {
		return JoinResult{}, kernel.Errf(kernel.CodeValidation, "department_id is required")
	}
	var out JoinResult
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		st, err := s.project(ctx, sub, projectID, authz.DepartmentsManage)
		if err != nil {
			return err
		}
		// Directory lookup only after authz, so callers without access learn nothing about departments.
		dept, err := s.Directory.Department(ctx, in.DepartmentID)
		if err != nil {
			return err
		}
		if !dept.Active {
			return kernel.Errf(kernel.CodeValidation, "department %s is not active", dept.ID)
		}
		if st.GovernanceFrozen {
			return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", st.FreezeReason)
		}
		m := s.meta(ctx, sub, in.Purpose)
		from := m.Now
		if in.ValidFrom != nil {
			from = in.ValidFrom.UTC()
		}
		jin := domain.JoinInput{ProjectID: st.ID, PrimaryDeptID: st.PrimaryDeptID, OwnerOrgID: st.OwnerOrgID,
			DepartmentID: dept.ID, OrganizationID: dept.OrgID, Purpose: in.Purpose, ValidFrom: from, ValidUntil: in.ValidUntil}
		probe := m
		if jin.CrossOrg() {
			probe.ApprovalRef = "pending" // validate everything except the approval now, so approvers see a valid request
		}
		p, err := domain.Join(jin, probe)
		if err != nil {
			return err
		}
		if err := s.noOverlap(ctx, st.ID, dept.ID, from, in.ValidUntil); err != nil {
			return err
		}
		if jin.CrossOrg() {
			// SEC-9: the joining department's organization must have an owner who can decide, and is not a party.
			if err := s.checkRequestOwner(ctx, sub.UserID, dept.OrgID, st.Origin.InitiatorID); err != nil {
				return err
			}
			payload := map[string]any{"department_id": dept.ID, "organization_id": dept.OrgID,
				"purpose": in.Purpose, "valid_from": from.Format(time.RFC3339Nano)}
			if in.ValidUntil != nil {
				payload["valid_until"] = in.ValidUntil.Format(time.RFC3339Nano)
			}
			out.Approval, err = s.Approvals.Open(ctx, st.ID, gdomain.KindCrossOrgParticipation, payload, m)
			return err
		}
		out.Participation = p
		return s.Repo.Create(ctx, p)
	})
	return out, err
}

// checkRequestOwner refuses a cross-organization join that no owner of orgID could decide (SEC-9, ADR-0020):
// no active owner is 403; an owner who requested or initiated the join is 409. The decision repeats both checks.
func (s *Service) checkRequestOwner(ctx context.Context, requester, orgID, initiator kernel.ExternalRef) error {
	owner, ok, err := s.Owners.ActiveOwnerID(ctx, orgID)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.Errf(kernel.CodeForbidden, "organization %s has no owner, so its departments cannot join another organization's project; an administrator must record one", orgID)
	}
	if owner == requester || owner == initiator {
		return kernel.Errf(kernel.CodeConflict, "the owner of organization %s requested or initiated this join and could never decide it", orgID)
	}
	return nil
}

func (s *Service) noOverlap(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, from time.Time, until *time.Time) error {
	overlap, err := s.Repo.Overlaps(ctx, projectID, dept, from, until)
	if err != nil {
		return err
	}
	if overlap {
		return kernel.Errf(kernel.CodeConflict, "department %s already participates in this project in that period", dept)
	}
	return nil
}

// Leave ends the participation of a department now. Ownership, members and
// resources are left alone; the history stays queryable.
func (s *Service) Leave(ctx context.Context, sub identity.Subject, projectID kernel.ID, dept kernel.ExternalRef, version int64, reason string) (*domain.Participation, error) {
	var out *domain.Participation
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		st, err := s.project(ctx, sub, projectID, authz.DepartmentsManage)
		if err != nil {
			return err
		}
		if st.GovernanceFrozen {
			return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", st.FreezeReason)
		}
		m := s.meta(ctx, sub, reason)
		p, err := s.Repo.Open(ctx, st.ID, dept, m.Now)
		if err != nil {
			return err
		}
		if p == nil {
			return kernel.Errf(kernel.CodeNotFound, "department %s does not participate in this project", dept)
		}
		if p.Version != version {
			return kernel.Errf(kernel.CodeVersionMismatch, "participation changed (version %d, you sent %d); reload and retry", p.Version, version)
		}
		before := p.Version
		if err := p.Leave(m); err != nil {
			return err
		}
		out = p
		return s.Repo.Save(ctx, p, before)
	})
	return out, err
}

// List returns the participations effective now, or at a past or future instant.
func (s *Service) List(ctx context.Context, sub identity.Subject, projectID kernel.ID, at *time.Time) ([]domain.Participation, error) {
	if _, err := s.project(ctx, sub, projectID, authz.ProjectRead); err != nil {
		return nil, err
	}
	t := s.Clock.Now()
	if at != nil {
		t = *at
	}
	return s.Repo.List(ctx, projectID, t)
}

// ExecuteApproval records an approved cross-organization participation. It runs in
// the decision's transaction and re-validates against the state at approval time.
func (s *Service) ExecuteApproval(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	str := func(k string) string { v, _ := a.Payload[k].(string); return v }
	dept, err := s.Directory.Department(ctx, kernel.ExternalRef(str("department_id")))
	if err != nil {
		return err
	}
	if !dept.Active || dept.OrgID != kernel.ExternalRef(str("organization_id")) {
		return kernel.Errf(kernel.CodeValidation, "department %s changed since the request; submit it again", dept.ID)
	}
	p, err := s.Projects.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	st := p.State()
	// The executor bypasses authz, so re-check what may have changed since the request.
	if st.GovernanceFrozen {
		return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", st.FreezeReason)
	}
	if !st.Status.Editable() {
		return kernel.Errf(kernel.CodeInvalidTransition, "project is %s; departments can no longer join", st.Status)
	}
	from := m.Now // participation starts when approved, never retroactively
	if v := str("valid_from"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return kernel.Errf(kernel.CodeValidation, "bad valid_from in approval payload")
		}
		if t.After(from) {
			from = t
		}
	}
	var until *time.Time
	if v := str("valid_until"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return kernel.Errf(kernel.CodeValidation, "bad valid_until in approval payload")
		}
		until = &t
	}
	m.Reason = str("purpose")
	part, err := domain.Join(domain.JoinInput{ProjectID: st.ID, PrimaryDeptID: st.PrimaryDeptID, OwnerOrgID: st.OwnerOrgID,
		DepartmentID: dept.ID, OrganizationID: dept.OrgID, Purpose: str("purpose"), ValidFrom: from, ValidUntil: until}, m)
	if err != nil {
		return err
	}
	if err := s.noOverlap(ctx, st.ID, dept.ID, from, until); err != nil {
		return err
	}
	return s.Repo.Create(ctx, part)
}

// RejectApproval has no effect on the project: a rejected join simply does not happen.
func (s *Service) RejectApproval(context.Context, *gdomain.Approval, kernel.Meta) error { return nil }
