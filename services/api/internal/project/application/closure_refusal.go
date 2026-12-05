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

// closureRefusalWindow coalesces closure_refused events: one per project and blocking set per window (CLS-6).
// Every refused request still gets its 409; only the journal entry and its outbox row are skipped.
const closureRefusalWindow = time.Hour

// refuseClosure refuses a close request made while the checklist blocks. The refusal is journaled and the
// 409 is returned through kernel.CommitErr, so the journal entry commits. Requests that are not
// refusals (wrong state, frozen, or nothing blocking) return nil and proceed.
func (s *Service) refuseClosure(ctx context.Context, sub identity.Subject, ref, reason string) error {
	// The checks read outside the unit of work, as before: they take no row locks, also for a keyed request.
	rd := kernel.OutsideUnitOfWork(ctx)
	p, err := s.readableProject(rd, sub, ref)
	if err != nil {
		return err
	}
	if err := s.Authz.Require(rd, sub, authz.GovernanceRequest, p.State()); err != nil {
		return err
	}
	// Only a CLOSING, unfrozen project reaches the checklist; other states keep their own errors
	// (invalid_transition, governance_frozen) from the precheck, and those are not refusals.
	if st := p.State(); st.Status != domain.Closing || st.GovernanceFrozen {
		return nil
	}
	items, blocking, err := s.evaluateClosure(rd, p, kernel.ID{})
	if err != nil || len(blocking) == 0 {
		return err
	}
	m := s.meta(ctx, sub, reason)
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		return s.journalRefusal(ctx, m, p.ID(), items, blocking)
	})
	if err != nil {
		return err
	}
	return &kernel.CommitErr{Err: kernel.Errf(kernel.CodeConflict, "closure checklist blocks the close: %s", strings.Join(blocking, ", "))}
}

// journalRefusal journals a closure refusal in the caller's unit of work, unless the same blocking set was
// journaled for the project within closureRefusalWindow. The journal is hash-chained: a skipped refusal adds
// no row, so the chain is unchanged.
func (s *Service) journalRefusal(ctx context.Context, m kernel.Meta, projectID kernel.ID, items []domain.ChecklistItem, blocking []string) error {
	seen, err := s.Journal.EventRecordedSince(ctx, projectID, domain.EvClosureRefused, blocking, m.Now.Add(-closureRefusalWindow))
	if err != nil || seen {
		return err
	}
	ev := m.NewEvent(domain.AggregateType, projectID, projectID, domain.EvClosureRefused,
		map[string]any{"blocking": blocking, "items": items})
	return s.Journal.Append(ctx, []kernel.Event{ev}, nil)
}
