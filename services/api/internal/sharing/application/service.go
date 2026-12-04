package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mdomain "github.com/aice09/plm-platform/services/api/internal/membership/domain"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	"github.com/aice09/plm-platform/services/api/internal/sharing/domain"
)

// Service runs revalidation and the Data Sharing notices. Port is nil when Data Sharing is not configured:
// revocations still happen in PLM, and their notices wait in the database until a port is connected.
type Service struct {
	UoW       kernel.UnitOfWork
	Repo      Repository
	Projects  ProjectReader
	Catalog   authz.RoleCatalog
	Directory organization.Directory
	Approvals ApprovalReader
	Authz     *authz.Authorizer
	Port      Port
	Clock     kernel.Clock
}

// Enabled reports whether a Data Sharing adapter is configured.
func (s *Service) Enabled() bool { return s.Port != nil }

// RevalidateProject checks every ACTIVE external grant of a project against the authorization rules and ends
// the ones that fail (SHR-1). It is the entry point for project transfer (TRF-1) and runs after an expiry.
// reason is stored in the journal with each revocation. Each grant is checked in its own transaction, so one
// failing grant does not stop the others; the errors are joined. It returns the number of grants ended.
// Grants whose validity has already ended are left to the expiry job.
func (s *Service) RevalidateProject(ctx context.Context, projectID kernel.ID, reason string) (int, error) {
	ids, err := s.Repo.ActiveExternal(ctx, projectID)
	if err != nil {
		return 0, err
	}
	revoked := 0
	var errs []error
	for _, id := range ids {
		ended := false
		err := s.UoW.Do(ctx, func(ctx context.Context) error {
			ms, err := s.Repo.Get(ctx, id)
			if err != nil {
				return err
			}
			now := s.Clock.Now()
			if ms.Status != mdomain.StatusActive || (ms.ValidUntil != nil && !now.Before(*ms.ValidUntil)) {
				return nil
			}
			v, err := s.verdict(ctx, ms)
			if err != nil {
				return err
			}
			if !v.Revoke {
				return nil
			}
			m := kernel.Meta{Actor: kernel.Actor{Service: "plm-sharing"}, Now: now, Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
			before := ms.Version
			if err := ms.Revoke(m, v.Rule); err != nil {
				return err
			}
			if err := s.Repo.Save(ctx, ms, before); err != nil {
				return err
			}
			ended = true
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("external grant %s: %w", id, err))
			continue
		}
		if ended {
			revoked++
		}
	}
	return revoked, errors.Join(errs...)
}

// verdict gathers the facts for one grant and applies the rules. A dependency failure is returned as an
// error, not read as a failed rule, so a directory outage never revokes grants by mistake.
func (s *Service) verdict(ctx context.Context, ms *mdomain.Membership) (domain.Verdict, error) {
	roles, err := s.Catalog.Roles(ctx)
	if err != nil {
		return domain.Verdict{}, err
	}
	role, known := roles[ms.RoleKey]
	p, err := s.Projects.Get(ctx, ms.ProjectID)
	if err != nil {
		return domain.Verdict{}, err
	}
	st := p.State()
	grantee, found, err := s.directoryUser(ctx, ms.UserID)
	if err != nil {
		return domain.Verdict{}, err
	}
	sponsor, sponsorFound, err := s.directoryUser(ctx, ms.SponsorID)
	if err != nil {
		return domain.Verdict{}, err
	}
	covered := false
	if known {
		covered, err = s.grantorCovers(ctx, ms, role, st)
		if err != nil {
			return domain.Verdict{}, err
		}
	}
	return domain.Evaluate(domain.Facts{
		RoleWithinAllowance:   known && authz.ExternalRoleWithinAllowance(role),
		ProjectRestricted:     string(st.Classification) == "RESTRICTED",
		UserActive:            found && grantee.Active,
		SponsorActiveInternal: sponsorFound && sponsor.Active && sponsor.Relationship == string(identity.Internal),
		GrantorCovered:        covered,
	}), nil
}

// grantorCovers re-runs the SEC-2 ceiling for the requester of the grant's approval: the grant stands only while
// that person may still grant this role on this project. The approval's decider is not the grantor, so the
// requester is read from the approval, not from the membership.
func (s *Service) grantorCovers(ctx context.Context, ms *mdomain.Membership, role mdomain.Role, st pdomain.State) (bool, error) {
	if ms.ApprovalRef == "" {
		return false, nil
	}
	approvalID, err := uuid.Parse(ms.ApprovalRef)
	if err != nil {
		return false, nil
	}
	a, err := s.Approvals.Get(ctx, approvalID)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	requester, found, err := s.directoryUser(ctx, a.RequestedBy)
	if err != nil || !found || !requester.Active {
		return false, err
	}
	grantor := identity.Subject{UserID: a.RequestedBy, Active: requester.Active, Relationship: identity.Relationship(requester.Relationship)}
	err = s.Authz.CanGrant(ctx, grantor, ms.UserID, role, st)
	if err == nil {
		return true, nil
	}
	if kernel.CodeOf(err) == kernel.CodeForbidden {
		return false, nil
	}
	return false, err
}

// directoryUser reads a directory entry. found is false only for a definitive not-found; any other error is returned.
func (s *Service) directoryUser(ctx context.Context, id kernel.ExternalRef) (organization.User, bool, error) {
	u, err := s.Directory.User(ctx, id)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return organization.User{}, false, nil
	}
	if err != nil {
		return organization.User{}, false, err
	}
	return u, true, nil
}

// Dispatch sends up to limit owed Data Sharing notices (spec 18.4). Each notice is sent and cleared in one
// transaction with the row locked, so a notice is never cleared without being accepted by the port. A failed
// notice stays owed, and the others in the batch still go out. It returns how many were sent.
func (s *Service) Dispatch(ctx context.Context, limit int) (int, error) {
	if s.Port == nil {
		return 0, nil
	}
	ids, err := s.Repo.NoticeDue(ctx, limit)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, id := range ids {
		sent := false
		err := s.UoW.Do(ctx, func(ctx context.Context) error {
			ms, err := s.Repo.ClaimNotice(ctx, id)
			if err != nil || ms == nil {
				return err
			}
			reason := ms.RemovalReason
			if reason == "" {
				reason = "validity ended"
			}
			r := Revocation{MembershipID: ms.ID, ProjectID: ms.ProjectID, UserID: ms.UserID, RoleKey: ms.RoleKey,
				Status: string(ms.Status), Reason: reason}
			switch {
			case ms.RemovedAt != nil:
				r.EndedAt = *ms.RemovedAt
			case ms.ValidUntil != nil:
				r.EndedAt = *ms.ValidUntil
			}
			if err := s.Port.Revoke(ctx, r); err != nil {
				return fmt.Errorf("data sharing refused the notice: %w", err)
			}
			m := kernel.Meta{Actor: kernel.Actor{Service: "plm-sharing"}, Now: s.Clock.Now(), Reason: "data sharing notified",
				CorrelationID: kernel.CorrelationID(ctx)}
			before := ms.Version
			if err := ms.MarkNoticeSent(m); err != nil {
				return err
			}
			if err := s.Repo.Save(ctx, ms, before); err != nil {
				return err
			}
			sent = true
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("sharing notice for membership %s: %w", id, err))
			continue
		}
		if sent {
			n++
		}
	}
	return n, errors.Join(errs...)
}
