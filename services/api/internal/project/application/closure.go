package application

import (
	"context"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// ClosureSources reads the facts the closure checklist needs from the membership,
// resource and governance contexts. exclude is an approval to leave out of the
// pending count (the close being decided); the zero ID excludes nothing.
type ClosureSources interface {
	ClosureFacts(ctx context.Context, projectID kernel.ID, now time.Time, exclude kernel.ID) (domain.ClosureFacts, error)
}

// Journal appends events and their outbox rows in the caller's unit of work.
type Journal interface {
	Append(ctx context.Context, events []kernel.Event, snapshot any) error
}

// ClosureChecklist is the read model of GET /v1/projects/{ref}/closure-checklist.
type ClosureChecklist struct {
	ProjectID kernel.ID              `json:"project_id"`
	Code      string                 `json:"code"`
	Status    domain.Status          `json:"status"`
	Closable  bool                   `json:"closable"`
	Blocking  []string               `json:"blocking"`
	Items     []domain.ChecklistItem `json:"items"`
}

// ClosureChecklist evaluates the closure checklist. Only people who can request a close may read it,
// because its counts (grants, resources, pending approvals) are not for every project reader.
func (s *Service) ClosureChecklist(ctx context.Context, sub identity.Subject, ref string) (ClosureChecklist, error) {
	p, err := s.readableProject(ctx, sub, ref)
	if err != nil {
		return ClosureChecklist{}, err
	}
	if err := s.Authz.Require(ctx, sub, authz.GovernanceRequest, p.State()); err != nil {
		return ClosureChecklist{}, err
	}
	items, blocking, err := s.evaluateClosure(ctx, p, kernel.ID{})
	if err != nil {
		return ClosureChecklist{}, err
	}
	st := p.State()
	return ClosureChecklist{ProjectID: st.ID, Code: st.Code, Status: st.Status, Closable: len(blocking) == 0,
		Blocking: blocking, Items: items}, nil
}

func (s *Service) evaluateClosure(ctx context.Context, p *domain.Project, exclude kernel.ID) ([]domain.ChecklistItem, []string, error) {
	f, err := s.Closure.ClosureFacts(ctx, p.ID(), s.Clock.Now(), exclude)
	if err != nil {
		return nil, nil, err
	}
	items := domain.EvaluateClosure(f)
	return items, domain.BlockingKeys(items), nil
}

// refuseClosure runs before a close request is opened. A refusal is journaled in its own
// transaction, so it survives the error that the caller receives. The request is not in a
// unit of work here, so the project row is not locked by this read.
func (s *Service) refuseClosure(ctx context.Context, sub identity.Subject, ref, reason string) error {
	p, err := s.readableProject(ctx, sub, ref)
	if err != nil {
		return err
	}
	if err := s.Authz.Require(ctx, sub, authz.GovernanceRequest, p.State()); err != nil {
		return err
	}
	// Only a CLOSING, unfrozen project reaches the checklist; other states keep their own errors
	// (invalid_transition, governance_frozen) from the precheck, and those are not refusals.
	if st := p.State(); st.Status != domain.Closing || st.GovernanceFrozen {
		return nil
	}
	items, blocking, err := s.evaluateClosure(ctx, p, kernel.ID{})
	if err != nil || len(blocking) == 0 {
		return err
	}
	ev := s.meta(ctx, sub, reason).NewEvent(domain.AggregateType, p.ID(), p.ID(), domain.EvClosureRefused,
		map[string]any{"blocking": blocking, "items": items})
	if err := s.UoW.Do(ctx, func(ctx context.Context) error { return s.Journal.Append(ctx, []kernel.Event{ev}, nil) }); err != nil {
		return err
	}
	return kernel.Errf(kernel.CodeConflict, "closure checklist blocks the close: %s", strings.Join(blocking, ", "))
}

// readableProject loads the project and checks the caller may read it (not found otherwise).
func (s *Service) readableProject(ctx context.Context, sub identity.Subject, ref string) (*domain.Project, error) {
	p, err := s.load(ctx, ref)
	if err != nil {
		return nil, err
	}
	if _, err := s.view(ctx, sub, p.State()); err != nil {
		return nil, err
	}
	return p, nil
}
