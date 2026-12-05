// Package application holds Governance use cases: opening approvals, deciding
// them step by step under separation of duties and executing the approved change
// exactly once, in the same transaction as the last decision.
package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

type Repository interface {
	Create(ctx context.Context, a *domain.Approval) error
	Save(ctx context.Context, a *domain.Approval, expectedVersion int64) error
	// Get loads the approval with its decisions.
	Get(ctx context.Context, id kernel.ID) (*domain.Approval, error)
	List(ctx context.Context, f ListFilter) (kernel.Page[domain.Approval], error)
	// PendingFor reports an open approval of kind on the project, if any.
	PendingFor(ctx context.Context, projectID kernel.ID, kind domain.Kind) (*domain.Approval, error)
	// PendingInvolving reports an open approval on any of the projects, as its project or among its involved projects.
	PendingInvolving(ctx context.Context, ids []kernel.ID) (*domain.Approval, error)
	// PendingLineageOn reports an open lineage approval that involves the project, if any.
	PendingLineageOn(ctx context.Context, id kernel.ID) (*domain.Approval, error)
	// LockProjects takes transaction-scoped locks on the projects, in the order given. Call it in a unit of work.
	LockProjects(ctx context.Context, ids []kernel.ID) error
}

type ListFilter struct {
	ProjectID *kernel.ID
	Status    string
	// RequiredRoles restricts the queue to approvals whose current step needs one of these roles.
	RequiredRoles []string
	Cursor        string
	Limit         int
}

// PolicyStore holds the approval policy table. Kinds without a row use DefaultSteps.
type PolicyStore interface {
	// Steps returns the stored steps of kind; found is false when the kind has no policy.
	Steps(ctx context.Context, kind domain.Kind) (steps []domain.Step, found bool, err error)
	// All returns every stored policy by kind.
	All(ctx context.Context) (map[domain.Kind][]domain.Step, error)
	Put(ctx context.Context, kind domain.Kind, steps []domain.Step, m kernel.Meta) error
	// Lock serializes policy changes of one kind until the caller's transaction ends.
	Lock(ctx context.Context, kind domain.Kind) error
}

// ProjectFacts gives governance the project state it needs for separation of duties and visibility.
type ProjectFacts interface {
	State(ctx context.Context, projectID kernel.ID) (pdomain.State, error)
}

// Executor applies an approved (or rejected) change in the current transaction.
type Executor interface {
	ExecuteApproval(ctx context.Context, a *domain.Approval, m kernel.Meta) error
	RejectApproval(ctx context.Context, a *domain.Approval, m kernel.Meta) error
}

// OwnerDirectory gives governance the active owner of an organization (ADR-0020). It returns the owner's user ID;
// ok is false when the organization has no owner that still counts. Read without a lock.
type OwnerDirectory interface {
	ActiveOwnerID(ctx context.Context, orgID kernel.ExternalRef) (owner kernel.ExternalRef, ok bool, err error)
}

// DefaultSteps is the policy of a kind without a stored policy: one decision by a plm-approver.
// It is the behaviour before the approval matrix existed.
func DefaultSteps() []domain.Step { return []domain.Step{{Role: identity.RoleApprover, Quorum: 1}} }

type Service struct {
	UoW       kernel.UnitOfWork
	Repo      Repository
	Projects  ProjectFacts
	Executors map[string]Executor // by kind prefix: "project", "membership"
	Policies  PolicyStore
	Audit     kernel.Auditor
	Clock     kernel.Clock
	Authz     *authz.Authorizer
	Owners    OwnerDirectory // decides cross-organization joins (SEC-9); nil only in tests of other kinds
}

func (s *Service) meta(ctx context.Context, sub identity.Subject, reason string) kernel.Meta {
	return kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
}

// StepsOf returns the policy of kind: the stored steps, or the default.
func (s *Service) StepsOf(ctx context.Context, kind domain.Kind) ([]domain.Step, error) {
	steps, found, err := s.Policies.Steps(ctx, kind)
	if err != nil {
		return nil, err
	}
	if !found {
		return DefaultSteps(), nil
	}
	return steps, nil
}

// Open creates a pending approval; callers have already authorized the request.
// The approval takes the policy steps current at this moment and keeps them.
// At most one pending approval per project and kind, except parallel kinds.
func (s *Service) Open(ctx context.Context, projectID kernel.ID, kind domain.Kind, payload map[string]any, m kernel.Meta) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		// Changes that share a project are checked and inserted one at a time: the advisory locks are taken before the
		// pending checks, in ID order, so two overlapping requests cannot both see the project free. Callers lock the
		// project rows first (global order: rows sorted, then advisory locks sorted; LIN-9).
		ids := append(domain.InvolvedProjectIDs(payload), projectID)
		if err := s.Repo.LockProjects(ctx, sortedIDs(ids)); err != nil {
			return err
		}
		a, err := s.open(ctx, projectID, kind, payload, m)
		out = a
		return err
	})
	return out, err
}

// sortedIDs returns ids in ascending order without duplicates: the one order in which projects are locked.
func sortedIDs(ids []kernel.ID) []kernel.ID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(x, y kernel.ID) int { return strings.Compare(x.String(), y.String()) })
	return slices.Compact(out)
}

func (s *Service) open(ctx context.Context, projectID kernel.ID, kind domain.Kind, payload map[string]any, m kernel.Meta) (*domain.Approval, error) {
	// Requests that are independent per person or department may run in parallel (see migration 0003).
	parallel := kind == domain.KindExternalAccess || kind == domain.KindCrossOrgParticipation
	if existing, err := s.Repo.PendingFor(ctx, projectID, kind); err != nil {
		return nil, err
	} else if existing != nil && !parallel {
		return nil, kernel.Errf(kernel.CodeConflict, "an approval of kind %s is already pending (%s)", kind, existing.ID)
	}
	// A lineage change and an open change on any project it involves would decide each other's outcome:
	// a split or merge ends the source's life, so the two cannot both stand. Refused both ways.
	if domain.IsLineage(kind) {
		ids := append(domain.InvolvedProjectIDs(payload), projectID)
		if other, err := s.Repo.PendingInvolving(ctx, ids); err != nil {
			return nil, err
		} else if other != nil {
			// generic refusal: no approval, kind or project id, since the requester may not see them
			return nil, kernel.Errf(kernel.CodeConflict, "another pending approval involves one of these projects; decide or cancel it first")
		}
	}
	if other, err := s.Repo.PendingLineageOn(ctx, projectID); err != nil {
		return nil, err
	} else if other != nil {
		return nil, kernel.Errf(kernel.CodeConflict, "a lineage change involving this project is pending; decide or cancel it first")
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
	steps, err := s.StepsOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	a, err := domain.Request(projectID, kind, payload, steps, m)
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

// Decide records a decision on the current step. A rejection ends the approval and
// applies its effect. An approval that meets a step's quorum moves on; the change is
// applied in the same transaction as the decision that meets the last step. version is
// the approval version the caller based the decision on; 0 skips the check (the API
// refuses 0 before it gets here).
func (s *Service) Decide(ctx context.Context, sub identity.Subject, id kernel.ID, version int64, approve bool, reason string) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		a, err := s.lockApproval(ctx, id)
		if err != nil {
			return err
		}
		out, err = s.decide(ctx, sub, a, version, 0, approve, reason)
		return err
	})
	return out, err
}

// lockApproval locks an approval for a decision or a cancel, in the global order: the project rows it involves
// (ascending id), then the approval row (LIN-11). The approval is first read without locks to learn its projects.
// After the project rows are held, it is read again with its row lock, and its project set must still be the one
// read first. The set cannot change in place (project_id and payload are written at Open only), so a mismatch is
// refused as a conflict rather than retried.
func (s *Service) lockApproval(ctx context.Context, id kernel.ID) (*domain.Approval, error) {
	pre, err := s.Repo.Get(kernel.OutsideUnitOfWork(ctx), id)
	if err != nil {
		return nil, err
	}
	ids := approvalProjects(pre)
	for _, pid := range ids {
		if _, err := s.Projects.State(ctx, pid); err != nil { // FOR UPDATE: the project row is locked here
			return nil, err
		}
	}
	a, err := s.Repo.Get(ctx, id) // FOR UPDATE on the approval row
	if err != nil {
		return nil, err
	}
	if !slices.Equal(approvalProjects(a), ids) {
		return nil, kernel.Errf(kernel.CodeConflict, "the approval changed while it was locked; reload and retry")
	}
	return a, nil
}

// approvalProjects returns the projects an approval involves, in the order their rows are locked.
func approvalProjects(a *domain.Approval) []kernel.ID {
	return sortedIDs(append(domain.InvolvedProjectIDs(a.Payload), a.ProjectID))
}

// DecideProposal decides the pending proposal approval of a project. projectVersion is the project version the
// caller based the decision on (0 skips the check). The version is compared after the project row is locked, in the
// decision transaction, so a change committed before the decision is refused and one that waits runs after it.
// Lock order is that of Decide (LIN-11): the project rows in ID order, then the approval row; no advisory lock.
func (s *Service) DecideProposal(ctx context.Context, sub identity.Subject, projectID kernel.ID, projectVersion int64, approve bool, reason string) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		pending, err := s.Repo.PendingFor(ctx, projectID, domain.KindProjectApproval) // unlocked: a hint for the lock below
		if err != nil {
			return err
		}
		if pending == nil {
			// No approval row to order against, so the project row is locked first to answer the version check.
			st, err := s.Projects.State(ctx, projectID)
			if err != nil {
				return err
			}
			if projectVersion != 0 && st.Version != projectVersion {
				return versionMismatch("project", st.Version, projectVersion)
			}
			return kernel.Errf(kernel.CodeInvalidTransition, "the project has no pending proposal approval")
		}
		a, err := s.lockApproval(ctx, pending.ID)
		if err != nil {
			return err
		}
		out, err = s.decide(ctx, sub, a, 0, projectVersion, approve, reason)
		return err
	})
	return out, err
}

func versionMismatch(what string, current, sent int64) error {
	return kernel.Errf(kernel.CodeVersionMismatch, "%s changed (version %d, you sent %d); reload and retry", what, current, sent)
}

// decide applies a decision to a, already locked in the caller's unit of work. approvalVersion and projectVersion
// are the versions the caller based the decision on; 0 skips a check.
func (s *Service) decide(ctx context.Context, sub identity.Subject, a *domain.Approval, approvalVersion, projectVersion int64,
	approve bool, reason string) (*domain.Approval, error) {
	// The involved project rows are already locked by lockApproval, in ID order, so these reads do not wait. No
	// advisory lock here: the global order is rows sorted, then the approval, then advisory locks sorted (LIN-9, LIN-11).
	states := map[kernel.ID]pdomain.State{}
	for _, pid := range approvalProjects(a) {
		st, err := s.Projects.State(ctx, pid)
		if err != nil {
			return nil, err
		}
		states[pid] = st
	}
	p := states[a.ProjectID]
	// Checked at every step: RequiredRole is the role of the current step. A lineage change involves
	// more projects, and the initiator of each of them is a party to it.
	excluded := []kernel.ExternalRef{a.RequestedBy, p.Origin.InitiatorID, subjectOf(a)}
	for _, pid := range domain.InvolvedProjectIDs(a.Payload) {
		if pid != a.ProjectID {
			excluded = append(excluded, states[pid].Origin.InitiatorID)
		}
	}
	if err := authz.CanDecideApproval(sub, a.RequiredRole, excluded...); err != nil {
		return nil, err
	}
	if a.Kind == domain.KindCrossOrgParticipation {
		if err := s.checkReceivingOwner(ctx, sub, a, p.Origin.InitiatorID); err != nil {
			return nil, err
		}
	}
	if projectVersion != 0 && p.Version != projectVersion {
		return nil, versionMismatch("project", p.Version, projectVersion)
	}
	if approvalVersion != 0 && a.Version != approvalVersion {
		return nil, versionMismatch("approval", a.Version, approvalVersion)
	}
	before := a.Version
	m := s.meta(ctx, sub, reason)
	if err := a.Decide(approve, m); err != nil {
		return nil, err
	}
	ex, err := s.executor(a.Kind)
	if err != nil {
		return nil, err
	}
	m.ApprovalRef = a.ID.String()
	switch a.Status {
	case domain.Approved:
		if err := ex.ExecuteApproval(ctx, a, m); err != nil {
			return nil, err
		}
		if err := a.MarkExecuted(m); err != nil {
			return nil, err
		}
	case domain.Rejected:
		if err := ex.RejectApproval(ctx, a, m); err != nil {
			return nil, err
		}
	}
	return a, s.Repo.Save(ctx, a, before)
}

// checkReceivingOwner (SEC-9, ADR-0020) lets only the active owner of the joining department's organization decide a
// participation.cross_org approval, checked at every decision so pending requests are covered. The owner may not be
// the requester or the initiator (409, the approval could never be decided). The read takes no lock; a is locked.
func (s *Service) checkReceivingOwner(ctx context.Context, sub identity.Subject, a *domain.Approval, initiator kernel.ExternalRef) error {
	org := refOf(a.Payload["organization_id"])
	owner, ok, err := s.Owners.ActiveOwnerID(ctx, org)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.Errf(kernel.CodeForbidden, "organization %s has no owner, so this join cannot be decided", org)
	}
	if owner == a.RequestedBy || owner == initiator {
		return kernel.Errf(kernel.CodeConflict, "the owner of organization %s requested or initiated this join and cannot decide it", org)
	}
	if owner != sub.UserID {
		return kernel.Errf(kernel.CodeForbidden, "only the owner of organization %s may decide this join", org)
	}
	return nil
}

// refOf reads an ID from a payload value: typed in memory, a plain string once stored.
func refOf(v any) kernel.ExternalRef {
	switch x := v.(type) {
	case kernel.ExternalRef:
		return x
	case string:
		return kernel.ExternalRef(x)
	}
	return ""
}

// Cancel withdraws a pending approval; only its requester may. version is the approval version the caller based
// the cancel on; 0 skips the check (the API refuses 0 before it gets here).
func (s *Service) Cancel(ctx context.Context, sub identity.Subject, id kernel.ID, version int64, reason string) (*domain.Approval, error) {
	var out *domain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		a, err := s.lockApproval(ctx, id)
		if err != nil {
			return err
		}
		if a.RequestedBy != sub.UserID {
			return kernel.Errf(kernel.CodeForbidden, "only the requester may cancel")
		}
		if version != 0 && a.Version != version {
			return versionMismatch("approval", a.Version, version)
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
// return) has made the request moot. It runs in the caller's unit of work, after the
// caller has locked the project row: the project-then-approval order of LIN-11.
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

// subjectOf returns the person a membership or external-access change is about, if the payload names one.
// Such a person never decides the change, even if their directory relationship changed since the request.
func subjectOf(a *domain.Approval) kernel.ExternalRef {
	switch v := a.Payload["user_id"].(type) {
	case kernel.ExternalRef:
		return v
	case string:
		return kernel.ExternalRef(v)
	}
	return ""
}

// canSee reports whether sub may see the approval: through a platform view (an active INTERNAL approver, auditor
// or holder of the step's role), or as a reader of its project. External identities see only projects they can
// read as members. cache holds the project readability already computed for this request.
func (s *Service) canSee(ctx context.Context, sub identity.Subject, a *domain.Approval, cache map[kernel.ID]bool) (bool, error) {
	if authz.PlatformView(sub, a.RequiredRole) {
		return true, nil
	}
	// A lineage change names other projects in its payload. A reader of the anchor alone must not see them, so the
	// subject must read every involved project (LIN-6, SEC-30).
	ids := []kernel.ID{a.ProjectID}
	if domain.IsLineage(a.Kind) {
		ids = append(ids, domain.InvolvedProjectIDs(a.Payload)...)
	}
	for _, id := range ids {
		ok, err := s.readable(ctx, sub, id, cache)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// readable reports whether sub may read project id, memoised in cache for one request.
func (s *Service) readable(ctx context.Context, sub identity.Subject, id kernel.ID, cache map[kernel.ID]bool) (bool, error) {
	if ok, seen := cache[id]; seen {
		return ok, nil
	}
	p, err := s.Projects.State(ctx, id)
	if err != nil {
		return false, err
	}
	perms, err := s.Authz.Permissions(ctx, sub, p)
	if err != nil {
		return false, err
	}
	cache[id] = perms[authz.ProjectRead]
	return cache[id], nil
}

// Get returns an approval the caller may see (see canSee). Otherwise it is not found.
func (s *Service) Get(ctx context.Context, sub identity.Subject, id kernel.ID) (*domain.Approval, error) {
	a, err := s.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.canSee(ctx, sub, a, map[kernel.ID]bool{})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, kernel.Errf(kernel.CodeNotFound, "approval not found")
	}
	return a, nil
}

// List returns the approvals the caller may see (see canSee). Approvers and auditors see the whole queue; holders
// of other platform roles see the approvals whose current step needs one of their roles; anyone else must filter
// by a project they can read.
func (s *Service) List(ctx context.Context, sub identity.Subject, f ListFilter) (kernel.Page[domain.Approval], error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.ProjectID != nil {
		ok, err := s.projectFilterAllowed(ctx, sub, *f.ProjectID)
		if err != nil {
			return kernel.Page[domain.Approval]{}, err
		}
		if !ok {
			return kernel.Page[domain.Approval]{}, kernel.Errf(kernel.CodeNotFound, "project not found")
		}
	} else if !sub.HasRole(identity.RoleApprover) && !sub.HasRole(identity.RoleAuditor) {
		if len(sub.PlatformRoles) == 0 {
			return kernel.Page[domain.Approval]{}, kernel.Errf(kernel.CodeForbidden, "filter by a project you can read")
		}
		f.RequiredRoles = slices.Clone(sub.PlatformRoles)
	}
	return s.visible(ctx, sub, f)
}

// projectFilterAllowed lets a project filter through to the rows, which canSee filters again. The platform view
// (an active INTERNAL approver or auditor, as in authz.PlatformView) sees any project's queue. Everyone else,
// including a step-role holder such as plm-security, must read the project as a member. A project that does not
// exist and one the caller cannot read both return false, so the caller gets the same not found.
func (s *Service) projectFilterAllowed(ctx context.Context, sub identity.Subject, projectID kernel.ID) (bool, error) {
	if sub.Active && sub.Relationship == identity.Internal && (sub.HasRole(identity.RoleApprover) || sub.HasRole(identity.RoleAuditor)) {
		return true, nil
	}
	p, err := s.Projects.State(ctx, projectID)
	if kernel.CodeOf(err) == kernel.CodeNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	perms, err := s.Authz.Permissions(ctx, sub, p)
	if err != nil {
		return false, err
	}
	return perms[authz.ProjectRead], nil
}

// scanFactor caps the rows one request scans, as a multiple of the page size (SEC-31). Hidden rows cost a scan
// but never a result, so an unbounded scan would hold a request for as long as the queue is long.
const scanFactor = 10

// visible pages through the queue and keeps the rows the caller may see. When the scan cap is reached it returns
// what it has, and the cursor is the last scanned row, so a page can be short or empty and still have a cursor.
// Otherwise the cursor is the last returned row, and hidden rows after it are scanned again on the next page.
func (s *Service) visible(ctx context.Context, sub identity.Subject, f ListFilter) (kernel.Page[domain.Approval], error) {
	out := kernel.Page[domain.Approval]{Items: []domain.Approval{}}
	readableByProject := map[kernel.ID]bool{}
	maxScan, scanned := scanFactor*f.Limit, 0
	var lastScanned kernel.ID
	for {
		page, err := s.Repo.List(ctx, f)
		if err != nil {
			return out, err
		}
		for i := range page.Items {
			a := &page.Items[i]
			if scanned == maxScan { // more rows follow the last scanned one
				out.NextCursor = lastScanned.String()
				return out, nil
			}
			scanned++
			lastScanned = a.ID
			ok, err := s.canSee(ctx, sub, a, readableByProject)
			if err != nil {
				return out, err
			}
			if !ok {
				continue
			}
			if len(out.Items) == f.Limit {
				out.NextCursor = out.Items[len(out.Items)-1].ID.String()
				return out, nil
			}
			out.Items = append(out.Items, *a)
		}
		if page.NextCursor == "" {
			return out, nil
		}
		f.Cursor = page.NextCursor
	}
}

// PolicyView is one kind's approval policy as administrators see it.
type PolicyView struct {
	Kind    domain.Kind   `json:"kind"`
	Steps   []domain.Step `json:"steps"`
	Default bool          `json:"default"` // no policy is stored: the single-step default applies
}

// ListPolicies lists the policy of every approval kind. Administrators only.
func (s *Service) ListPolicies(ctx context.Context, sub identity.Subject) ([]PolicyView, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return nil, err
	}
	stored, err := s.Policies.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PolicyView, 0, len(domain.Kinds))
	for _, k := range domain.Kinds {
		out = append(out, s.view(k, stored))
	}
	return out, nil
}

// GetPolicy returns the policy of one kind. Administrators only.
func (s *Service) GetPolicy(ctx context.Context, sub identity.Subject, kind domain.Kind) (PolicyView, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return PolicyView{}, err
	}
	if !slices.Contains(domain.Kinds, kind) {
		return PolicyView{}, kernel.Errf(kernel.CodeNotFound, "approval kind %s not found", kind)
	}
	steps, err := s.StepsOf(ctx, kind)
	if err != nil {
		return PolicyView{}, err
	}
	_, found, err := s.Policies.Steps(ctx, kind)
	if err != nil {
		return PolicyView{}, err
	}
	return PolicyView{Kind: kind, Steps: steps, Default: !found}, nil
}

func (s *Service) view(k domain.Kind, stored map[domain.Kind][]domain.Step) PolicyView {
	steps, found := stored[k]
	if !found {
		return PolicyView{Kind: k, Steps: DefaultSteps(), Default: true}
	}
	return PolicyView{Kind: k, Steps: steps}
}

// SetPolicy replaces the steps of one kind for approvals opened from now on. Approvals
// already open keep the steps they were opened with. Administrators only; audited.
func (s *Service) SetPolicy(ctx context.Context, sub identity.Subject, kind domain.Kind, steps []domain.Step, reason string) (PolicyView, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return PolicyView{}, err
	}
	if !slices.Contains(domain.Kinds, kind) {
		return PolicyView{}, kernel.Errf(kernel.CodeNotFound, "approval kind %s not found", kind)
	}
	if err := domain.ValidateSteps(steps); err != nil {
		return PolicyView{}, err
	}
	for i, st := range steps {
		// The administrator who edits policies never decides the approvals they govern.
		if st.Role == identity.RolePlatformAdmin {
			return PolicyView{}, kernel.Errf(kernel.CodeValidation, "step %d: %s cannot decide approvals", i+1, st.Role)
		}
	}
	if reason == "" {
		return PolicyView{}, kernel.Errf(kernel.CodeValidation, "a policy change needs a reason")
	}
	var out PolicyView
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		// Lock first, then read: `before` is the policy this change replaces, and the audit row must show it exactly.
		if err := s.Policies.Lock(ctx, kind); err != nil {
			return err
		}
		before, err := s.GetPolicy(ctx, sub, kind)
		if err != nil {
			return err
		}
		m := s.meta(ctx, sub, reason)
		if err := s.Policies.Put(ctx, kind, steps, m); err != nil {
			return err
		}
		out = PolicyView{Kind: kind, Steps: steps}
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: m.Now, Actor: m.Actor, Action: "approval_policy.set",
			Target: string(kind), Reason: reason, Before: before, After: out, CorrelationID: m.CorrelationID})
	})
	return out, err
}
