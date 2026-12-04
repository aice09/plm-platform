package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	"github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// Service runs the resource request use cases. Port is nil when RMS is not
// configured; every request-facing use case then fails closed.
type Service struct {
	UoW      kernel.UnitOfWork
	Repo     Repository
	Projects ProjectReader
	Authz    *authz.Authorizer
	Port     Port
	Clock    kernel.Clock
}

// Enabled reports whether an RMS adapter is configured.
func (s *Service) Enabled() bool { return s.Port != nil }

// Require refuses resource operations when no RMS adapter is configured.
func (s *Service) Require() error {
	if s.Port == nil {
		return kernel.Errf(kernel.CodeDependency, "resource management (RMS) is not configured in this environment")
	}
	return nil
}

// project loads the project and checks the caller holds perm on it. A project
// the caller cannot read is reported as not found.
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

// Create records a resource request for an active project. The quota and
// capacity check goes through the RMS port before anything is recorded.
func (s *Service) Create(ctx context.Context, sub identity.Subject, projectID kernel.ID, in domain.Input) (*domain.Request, error) {
	if err := s.Require(); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var out *domain.Request
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		st, err := s.project(ctx, sub, projectID, authz.ResourcesRequest)
		if err != nil {
			return err
		}
		// Conservative rule: only an ACTIVE project may request resources (no approval kind exists yet).
		if st.Status != pdomain.Active {
			return kernel.Errf(kernel.CodeInvalidTransition, "project is %s; resource requests need an active project", st.Status)
		}
		if st.GovernanceFrozen {
			return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", st.FreezeReason)
		}
		r, err := domain.NewRequest(st.ID, in, s.meta(ctx, sub, in.Purpose))
		if err != nil {
			return err
		}
		d, err := s.Port.Check(ctx, *r)
		if err != nil {
			return err
		}
		if !d.Allowed {
			return kernel.Errf(kernel.CodeValidation, "RMS refused the request: %s", d.Reason)
		}
		out = r
		return s.Repo.Create(ctx, r)
	})
	return out, err
}

// List returns the requests of a project, oldest first.
func (s *Service) List(ctx context.Context, sub identity.Subject, projectID kernel.ID) ([]domain.Request, error) {
	if err := s.Require(); err != nil {
		return nil, err
	}
	if _, err := s.project(ctx, sub, projectID, authz.ResourcesRead); err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, projectID)
}

// Get returns one request of a project. A request of another project is not found.
func (s *Service) Get(ctx context.Context, sub identity.Subject, projectID, id kernel.ID) (*domain.Request, error) {
	if err := s.Require(); err != nil {
		return nil, err
	}
	if _, err := s.project(ctx, sub, projectID, authz.ResourcesRead); err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, projectID, id)
}

// Resources returns the projection of the resources RMS reports for a project.
func (s *Service) Resources(ctx context.Context, sub identity.Subject, projectID kernel.ID) ([]domain.Resource, error) {
	if err := s.Require(); err != nil {
		return nil, err
	}
	if _, err := s.project(ctx, sub, projectID, authz.ResourcesRead); err != nil {
		return nil, err
	}
	return s.Repo.Resources(ctx, projectID)
}

// ResolveConflict closes a project_conflict finding with a reason. Only a platform administrator may: the model
// has no resource owner (a projection belongs to a project, not a person), so the owner alternative in the backlog
// is not modelled. The caller has already read the project. The resolution is journalled with the reason.
func (s *Service) ResolveConflict(ctx context.Context, sub identity.Subject, projectID kernel.ID, rmsResourceID, reason string) error {
	if err := s.Require(); err != nil {
		return err
	}
	if err := authz.CanAdminister(sub); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a resolution needs a reason")
	}
	return s.UoW.Do(ctx, func(ctx context.Context) error {
		return s.Repo.ResolveConflict(ctx, projectID, rmsResourceID, s.meta(ctx, sub, reason))
	})
}

// Dispatch submits due requests to RMS and polls running operations. Each
// request gets its own transaction: it is claimed with a row lock, advanced,
// and saved or rolled back alone. A transient RMS error keeps the request and
// backs it off. A database error on one request is returned after the rest of
// the batch has run, so one bad row cannot stall the others. It returns how
// many requests advanced.
func (s *Service) Dispatch(ctx context.Context, limit int) (int, error) {
	if s.Port == nil {
		return 0, nil
	}
	ids, err := s.Repo.DueIDs(ctx, s.Clock.Now(), limit)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, id := range ids {
		advanced := false
		err := s.UoW.Do(ctx, func(ctx context.Context) error {
			r, err := s.Repo.Claim(ctx, id, s.Clock.Now())
			if err != nil || r == nil { // nil: taken by another worker or no longer due
				return err
			}
			if err := s.advance(ctx, r); err != nil {
				return err
			}
			advanced = true
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("resource request %s: %w", id, err))
			continue
		}
		if advanced {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) advance(ctx context.Context, r *domain.Request) error {
	now := s.Clock.Now()
	m := kernel.Meta{Actor: kernel.Actor{Service: "plm-rms"}, Now: now, Reason: "RMS dispatch",
		CorrelationID: kernel.CorrelationID(ctx)}
	before := r.Version
	var err error
	switch r.Status {
	case domain.Pending:
		err = s.submit(ctx, r, m)
	case domain.Running:
		err = s.poll(ctx, r, m)
	}
	if err != nil {
		return err
	}
	return s.Repo.Save(ctx, r, before)
}

func (s *Service) submit(ctx context.Context, r *domain.Request, m kernel.Meta) error {
	opID, err := s.Port.Submit(ctx, *r)
	if err == nil && opID == "" {
		err = kernel.Errf(kernel.CodeDependency, "RMS returned no operation id")
	}
	switch {
	case err == nil:
		return r.Accept(opID, m)
	case kernel.CodeOf(err) == kernel.CodeValidation:
		return r.Finish(domain.Failed, message(err), m)
	}
	r.Retry(err, m.Now)
	if r.Exhausted() {
		return r.Finish(domain.Failed, fmt.Sprintf("gave up after %d attempts: %s", r.Attempts, r.LastError), m)
	}
	return nil
}

func (s *Service) poll(ctx context.Context, r *domain.Request, m kernel.Meta) error {
	op, err := s.Port.Operation(ctx, r.OperationID)
	if err != nil {
		r.Retry(err, m.Now) // unknown status is not a failure: keep waiting
		return nil
	}
	switch op.State {
	case domain.Succeeded:
		rs := make([]domain.Resource, 0, len(op.Resources))
		for _, res := range op.Resources {
			id := r.ID
			res.ProjectID, res.RequestID, res.SyncedAt = r.ProjectID, &id, m.Now
			rs = append(rs, res)
		}
		conflicts, err := s.Repo.UpsertResources(ctx, rs)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 { // owned by another project: recorded, never moved
			if _, err := s.Repo.OpenDrift(ctx, conflicts, m); err != nil {
				return err
			}
		}
		return r.Finish(domain.Succeeded, "", m)
	case domain.Failed:
		return r.Finish(domain.Failed, op.Reason, m)
	}
	r.Reschedule(m.Now)
	return nil
}

func message(err error) string {
	var e *kernel.Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// MeasureStale counts RUNNING operations older than domain.StaleRunningAfter and
// exports the count. Polling never gives up, so this is the only stuck-operation signal.
func (s *Service) MeasureStale(ctx context.Context) (int, error) {
	if s.Port == nil {
		return 0, nil
	}
	return s.Repo.MeasureStaleRunning(ctx, s.Clock.Now().Add(-domain.StaleRunningAfter))
}

// ReconcileResult counts what one reconciliation pass found.
type ReconcileResult struct{ Drift, Projects int }

// Reconcile compares the projections with what RMS reports, one project at a
// time. Each project is checked in its own transaction, and its projections are
// read inside it. Under READ COMMITTED this does not stop a concurrent poll from
// committing in between, so a finding can be transient; the next pass re-checks
// and resolves it. RMS is authoritative, so mismatched projections take the RMS values.
// A project whose check fails is skipped, keeps its open findings, and the pass
// continues; the errors are returned joined at the end.
func (s *Service) Reconcile(ctx context.Context) (ReconcileResult, error) {
	var res ReconcileResult
	if s.Port == nil {
		return res, nil
	}
	ids, err := s.Repo.ProjectsWithResources(ctx)
	if err != nil {
		return res, err
	}
	var errs []error
	for _, pid := range ids {
		var found int
		err := s.UoW.Do(ctx, func(ctx context.Context) error {
			now := s.Clock.Now()
			remote, err := s.Port.Resources(ctx, pid)
			if err != nil {
				return err
			}
			local, err := s.Repo.Resources(ctx, pid)
			if err != nil {
				return err
			}
			drift, refresh := domain.Compare(pid, local, remote, now)
			if _, err := s.Repo.UpsertResources(ctx, refresh); err != nil {
				return err
			}
			found = len(drift)
			_, err = s.Repo.RecordDrift(ctx, pid, drift, kernel.Meta{Actor: kernel.Actor{Service: "plm-reconciler"},
				Now: now, Reason: "RMS reconciliation"})
			return err
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("project %s: %w", pid, err))
			continue
		}
		res.Drift += found
		if found > 0 {
			res.Projects++
		}
	}
	return res, errors.Join(errs...)
}
