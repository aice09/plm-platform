// Package application holds Membership use cases.
package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/membership/domain"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

type Repository interface {
	Create(ctx context.Context, m *domain.Membership) error
	Save(ctx context.Context, m *domain.Membership, expectedVersion int64) error
	Get(ctx context.Context, id kernel.ID) (*domain.Membership, error)
	// List returns memberships of a project; at != nil restricts to those effective then.
	List(ctx context.Context, projectID kernel.ID, at *time.Time, includeEnded bool) ([]domain.Membership, error)
	HasOverlap(ctx context.Context, projectID kernel.ID, user kernel.ExternalRef, role string, from time.Time, until *time.Time) (bool, error)
	DueForExpiry(ctx context.Context, now time.Time, limit int) ([]*domain.Membership, error)
	ProjectsOf(ctx context.Context, user kernel.ExternalRef, at time.Time) ([]kernel.ID, error)
}

// ProjectReader is the narrow view of projects membership needs.
type ProjectReader interface {
	Get(ctx context.Context, id kernel.ID) (*pdomain.Project, error)
}

type ApprovalOpener interface {
	Open(ctx context.Context, projectID kernel.ID, kind gdomain.Kind, payload map[string]any, m kernel.Meta) (*gdomain.Approval, error)
}

// Revalidator re-checks a project's external grants against the authorization rules (SHR-1). It returns how
// many grants it ended. Membership calls it after an expiry; transfer (TRF-1) calls it directly.
type Revalidator interface {
	RevalidateProject(ctx context.Context, projectID kernel.ID, reason string) (int, error)
}

type Service struct {
	UoW        kernel.UnitOfWork
	Repo       Repository
	Projects   ProjectReader
	Catalog    authz.RoleCatalog
	RoleWrites RoleStore
	Audit      kernel.Auditor
	Directory  organization.Directory
	Authz      *authz.Authorizer
	Approvals  ApprovalOpener
	Clock      kernel.Clock
	// Revalidator is optional; nil skips revalidation after expiry (unit tests only).
	Revalidator Revalidator
}

type AddInput struct {
	UserID        kernel.ExternalRef
	Role          string
	ValidFrom     *time.Time
	ValidUntil    *time.Time
	SponsorID     kernel.ExternalRef
	Justification string
}

// AddResult is either a membership or, for external users, a pending approval.
type AddResult struct {
	Membership *domain.Membership `json:"membership,omitempty"`
	Approval   *gdomain.Approval  `json:"approval,omitempty"`
}

func (s *Service) project(ctx context.Context, sub identity.Subject, id kernel.ID, perm authz.Permission) (*pdomain.Project, error) {
	p, err := s.Projects.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	perms, err := s.Authz.Permissions(ctx, sub, p.State())
	if err != nil {
		return nil, err
	}
	if !perms[authz.ProjectRead] {
		return nil, kernel.Errf(kernel.CodeNotFound, "project not found")
	}
	if !perms[perm] {
		return nil, kernel.Errf(kernel.CodeForbidden, "%s is not allowed on this project", perm)
	}
	return p, nil
}

// Add adds an internal member directly. External users and researchers go
// through a membership.external_access approval first (spec §4.4).
func (s *Service) Add(ctx context.Context, sub identity.Subject, projectID kernel.ID, in AddInput, reason string) (AddResult, error) {
	user, err := s.Directory.User(ctx, in.UserID)
	if err != nil {
		return AddResult{}, err
	}
	if in.SponsorID != "" {
		sp, err := s.Directory.User(ctx, in.SponsorID)
		if err != nil {
			return AddResult{}, err
		}
		if !sp.Active || sp.Relationship != string(identity.Internal) {
			return AddResult{}, kernel.Errf(kernel.CodeValidation, "the sponsor must be an active internal user")
		}
	}
	var out AddResult
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		p, err := s.project(ctx, sub, projectID, authz.MembersManage)
		if err != nil {
			return err
		}
		if reason == "" {
			reason = in.Justification
		}
		m := kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
		in2, err := s.input(ctx, p.ID(), user, in, m.Now)
		if err != nil {
			return err
		}
		if err := s.Authz.CanGrant(ctx, sub, in.UserID, in2.Role, p.State()); err != nil {
			return err
		}
		if user.Relationship != string(identity.Internal) {
			// Validate everything except the approval now, so approvers see a valid request.
			probe := m
			probe.ApprovalRef = "pending"
			if _, err := domain.Add(in2, probe); err != nil {
				return err
			}
			payload := map[string]any{"user_id": in.UserID, "role": in.Role, "sponsor_id": in.SponsorID,
				"justification": in.Justification, "valid_from": in2.ValidFrom.Format(time.RFC3339Nano)}
			if in.ValidUntil != nil {
				payload["valid_until"] = in.ValidUntil.Format(time.RFC3339Nano)
			}
			a, err := s.Approvals.Open(ctx, p.ID(), gdomain.KindExternalAccess, payload, m)
			out.Approval = a
			return err
		}
		ms, err := s.create(ctx, in2, m)
		out.Membership = ms
		return err
	})
	return out, err
}

func (s *Service) input(ctx context.Context, projectID kernel.ID, user organization.User, in AddInput, now time.Time) (domain.AddInput, error) {
	roles, err := s.Catalog.Roles(ctx)
	if err != nil {
		return domain.AddInput{}, err
	}
	role, ok := roles[in.Role]
	if !ok {
		return domain.AddInput{}, kernel.Errf(kernel.CodeValidation, "unknown role %q", in.Role)
	}
	from := now
	if in.ValidFrom != nil {
		from = in.ValidFrom.UTC()
	}
	return domain.AddInput{ProjectID: projectID, UserID: user.ID, Relationship: user.Relationship, UserActive: user.Active,
		Role: role, ValidFrom: from, ValidUntil: in.ValidUntil, SponsorID: in.SponsorID, Justification: in.Justification}, nil
}

func (s *Service) create(ctx context.Context, in domain.AddInput, m kernel.Meta) (*domain.Membership, error) {
	overlap, err := s.Repo.HasOverlap(ctx, in.ProjectID, in.UserID, in.Role.Key, in.ValidFrom, in.ValidUntil)
	if err != nil {
		return nil, err
	}
	if overlap {
		return nil, kernel.Errf(kernel.CodeConflict, "user already holds role %s on this project in that period", in.Role.Key)
	}
	ms, err := domain.Add(in, m)
	if err != nil {
		return nil, err
	}
	return ms, s.Repo.Create(ctx, ms)
}

// ExecuteApproval creates the approved external membership.
func (s *Service) ExecuteApproval(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	str := func(k string) string { v, _ := a.Payload[k].(string); return v }
	user, err := s.Directory.User(ctx, kernel.ExternalRef(str("user_id")))
	if err != nil {
		return err
	}
	in := AddInput{UserID: user.ID, Role: str("role"), SponsorID: kernel.ExternalRef(str("sponsor_id")), Justification: str("justification")}
	for k, dst := range map[string]**time.Time{"valid_from": &in.ValidFrom, "valid_until": &in.ValidUntil} {
		if v := str(k); v != "" {
			t, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return kernel.Errf(kernel.CodeValidation, "bad %s in approval payload", k)
			}
			*dst = &t
		}
	}
	// The executor bypasses authz; the project may have closed since the request.
	p, err := s.Projects.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	if st := p.State(); !st.Status.Editable() {
		return kernel.Errf(kernel.CodeInvalidTransition, "project is %s; members can no longer be added", st.Status)
	}
	in2, err := s.input(ctx, a.ProjectID, user, in, m.Now)
	if err != nil {
		return err
	}
	// The grant is re-checked against the requester's permissions now: they may have changed since the request.
	requester, err := s.Directory.User(ctx, a.RequestedBy)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		// A 404 here would read as the approval missing. The approval stays pending until it is cancelled.
		return kernel.Errf(kernel.CodeConflict, "the requester is no longer in the directory, so the grant cannot be checked; cancel the approval and submit the request again")
	}
	if err != nil {
		return err
	}
	grantor := identity.Subject{UserID: a.RequestedBy, Active: requester.Active, Relationship: identity.Relationship(requester.Relationship)}
	if err := s.Authz.CanGrant(ctx, grantor, user.ID, in2.Role, p.State()); err != nil {
		return err
	}
	if in2.ValidFrom.Before(m.Now) { // access starts when approved, never retroactively
		in2.ValidFrom = m.Now
	}
	_, err = s.create(ctx, in2, m)
	return err
}

func (s *Service) RejectApproval(context.Context, *gdomain.Approval, kernel.Meta) error { return nil }

// Remove ends a membership.
func (s *Service) Remove(ctx context.Context, sub identity.Subject, projectID, membershipID kernel.ID, version int64, reason string) (*domain.Membership, error) {
	var out *domain.Membership
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		if _, err := s.project(ctx, sub, projectID, authz.MembersManage); err != nil {
			return err
		}
		ms, err := s.Repo.Get(ctx, membershipID)
		if err != nil || ms.ProjectID != projectID {
			return kernel.Errf(kernel.CodeNotFound, "membership not found")
		}
		if ms.Version != version {
			return kernel.Errf(kernel.CodeVersionMismatch, "membership changed (version %d, you sent %d); reload and retry", ms.Version, version)
		}
		before := ms.Version
		if err := ms.Remove(kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}); err != nil {
			return err
		}
		out = ms
		return s.Repo.Save(ctx, ms, before)
	})
	return out, err
}

// List returns members now, at a past instant (acceptance 19) or including ended ones.
func (s *Service) List(ctx context.Context, sub identity.Subject, projectID kernel.ID, at *time.Time, includeEnded bool) ([]domain.Membership, error) {
	if _, err := s.project(ctx, sub, projectID, authz.MembersRead); err != nil {
		return nil, err
	}
	if at == nil && !includeEnded {
		now := s.Clock.Now()
		at = &now
	}
	return s.Repo.List(ctx, projectID, at, includeEnded)
}

// ExpireDue is run by the worker: memberships past valid_until become EXPIRED and
// emit plm.project.member_expired.v1 for downstream revocation (acceptance 14).
func (s *Service) ExpireDue(ctx context.Context, batch int) (int, error) {
	n := 0
	var projects []kernel.ID
	seen := map[kernel.ID]bool{}
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		due, err := s.Repo.DueForExpiry(ctx, s.Clock.Now(), batch)
		if err != nil {
			return err
		}
		for _, ms := range due {
			before := ms.Version
			if err := ms.Expire(kernel.Meta{Actor: kernel.Actor{Service: "plm-worker"}, Now: s.Clock.Now(), Reason: "validity ended"}); err != nil {
				return err
			}
			if err := s.Repo.Save(ctx, ms, before); err != nil {
				return err
			}
			if ms.IsExternal() && !seen[ms.ProjectID] {
				seen[ms.ProjectID] = true
				projects = append(projects, ms.ProjectID)
			}
			n++
		}
		return nil
	})
	if err != nil || s.Revalidator == nil {
		return n, err
	}
	// Revalidation runs after the expiry commits, so a failing dependency cannot hold back the expiry itself.
	// A project whose revalidation fails is reported here and checked again at its next revalidation.
	var errs []error
	for _, pid := range projects {
		if _, err := s.Revalidator.RevalidateProject(ctx, pid, "membership expiry"); err != nil {
			errs = append(errs, fmt.Errorf("revalidate project %s after expiry: %w", pid, err))
		}
	}
	return n, errors.Join(errs...)
}

// Roles lists the role catalog.
func (s *Service) Roles(ctx context.Context) (map[string]domain.Role, error) {
	return s.Catalog.Roles(ctx)
}
