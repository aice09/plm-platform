// Package application holds the Project use cases. It orchestrates the
// domain, authorization and outbound ports; it never imports adapters.
package application

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Repository is the persistence port of the Project aggregate. Create and Save
// write state, journal events and outbox rows in the caller's transaction.
type Repository interface {
	Create(ctx context.Context, p *domain.Project) error
	Save(ctx context.Context, p *domain.Project, expectedVersion int64) error
	Get(ctx context.Context, id kernel.ID) (*domain.Project, error)
	GetByCode(ctx context.Context, code string) (*domain.Project, error)
	List(ctx context.Context, f ListFilter) (kernel.Page[domain.State], error)
	StateAt(ctx context.Context, id kernel.ID, at time.Time) (domain.State, error)
}

// EventLog reads the append-only journal.
type EventLog interface {
	ProjectEvents(ctx context.Context, projectID kernel.ID, cursor string, limit int) (kernel.Page[kernel.Event], error)
	Event(ctx context.Context, id kernel.ID) (kernel.Event, error)
}

// CodeAllocator hands out project codes that are never reused.
type CodeAllocator interface {
	Next(ctx context.Context, prefix string, year int) (string, error)
}

// ApprovalRequester opens governance approvals (implemented by the governance service).
type ApprovalRequester interface {
	Open(ctx context.Context, projectID kernel.ID, kind gdomain.Kind, payload map[string]any, m kernel.Meta) (*gdomain.Approval, error)
	// CancelPending withdraws the open approval of kind on the project, if there is one.
	CancelPending(ctx context.Context, projectID kernel.ID, kind gdomain.Kind, m kernel.Meta) error
}

type ListFilter struct {
	VisibleTo      kernel.ExternalRef // "" = all projects (auditors, admins)
	Status         string
	OwnerOrgID     string
	DepartmentID   string // primary or participating
	Classification string
	Query          string // name or code contains
	Cursor         string
	Limit          int
}

// Participations is the view of department participation a primary-department change needs.
type Participations interface {
	// Overlaps reports whether dept takes part in the project in any period overlapping [from, until).
	Overlaps(ctx context.Context, projectID kernel.ID, dept kernel.ExternalRef, from time.Time, until *time.Time) (bool, error)
}

type Service struct {
	UoW            kernel.UnitOfWork
	Repo           Repository
	Events         EventLog
	Codes          CodeAllocator
	Directory      organization.Directory
	Authz          *authz.Authorizer
	Approvals      ApprovalRequester
	Participations Participations
	Catalog        CatalogStore
	Audit          kernel.Auditor
	Clock          kernel.Clock
	CodePrefix     string
	Closure        ClosureSources
	Journal        Journal
	LineageRepo    LineageStore
}

// View is a project with what the caller may do with it.
type View struct {
	domain.State
	AllowedActions []domain.Action    `json:"allowed_actions"`
	Permissions    []authz.Permission `json:"permissions"`
}

func (s *Service) meta(ctx context.Context, sub identity.Subject, reason string) kernel.Meta {
	return kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
}

type CreateInput = domain.InitiateInput

// Create initiates a project (acceptance 1). Code is allocated when empty.
func (s *Service) Create(ctx context.Context, sub identity.Subject, in CreateInput) (View, error) {
	if err := authz.CanCreateProject(sub); err != nil {
		return View{}, err
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code != "" && strings.HasPrefix(strings.ToUpper(in.Code), strings.ToUpper(s.CodePrefix)+"-") {
		// would collide with a future allocated number (ADR-0008)
		return View{}, kernel.Errf(kernel.CodeValidation, "codes with prefix %s are allocated by PLM; leave code empty", s.CodePrefix)
	}
	if err := s.requireActive(ctx, ClassificationCatalog, strings.ToUpper(in.Classification)); err != nil {
		return View{}, err
	}
	t, err := s.typeKey(ctx, in.Type)
	if err != nil {
		return View{}, err
	}
	in.Type = t
	dept, err := s.Directory.Department(ctx, in.PrimaryDeptID)
	if err != nil {
		return View{}, err
	}
	if !dept.Active {
		return View{}, kernel.Errf(kernel.CodeValidation, "department %s is not active", dept.ID)
	}
	for _, id := range []kernel.ExternalRef{in.SponsorID, in.ManagerID, in.TechLeadID} {
		if id == "" {
			continue
		}
		u, err := s.Directory.User(ctx, id)
		if err != nil {
			return View{}, err
		}
		if !u.Active {
			return View{}, kernel.Errf(kernel.CodeValidation, "user %s is not active", id)
		}
	}
	var out View
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		if in.Code == "" {
			c, err := s.Codes.Next(ctx, s.CodePrefix, s.Clock.Now().Year())
			if err != nil {
				return err
			}
			in.Code = c
		}
		p, err := domain.Initiate(in, dept.OrgID, s.meta(ctx, sub, "project initiated"))
		if err != nil {
			return err
		}
		if err := s.Repo.Create(ctx, p); err != nil {
			return err
		}
		out = View{State: p.State(), AllowedActions: actions(sub, p.Status(), p.State().GovernanceFrozen, true)}
		return nil
	})
	return out, err
}

func (s *Service) view(ctx context.Context, sub identity.Subject, p domain.State) (View, error) {
	perms, err := s.Authz.Permissions(ctx, sub, p)
	if err != nil {
		return View{}, err
	}
	if !perms[authz.ProjectRead] {
		// Not found rather than forbidden: never reveal another project's existence.
		return View{}, kernel.Errf(kernel.CodeNotFound, "project not found")
	}
	v := View{State: p, AllowedActions: []domain.Action{}}
	for perm := range perms {
		v.Permissions = append(v.Permissions, perm)
	}
	slices.Sort(v.Permissions) // stable order for clients and ETags
	v.AllowedActions = actions(sub, p.Status, p.GovernanceFrozen, perms[authz.ProjectLifecycle])
	return v, nil
}

// actions lists what the caller may do next: the lifecycle actions valid from st when lifecycle is granted, and
// freeze whenever the caller may freeze, st allows it and the project is not frozen already (a freeze is not a
// lifecycle transition; a second freeze would be a no-op).
func actions(sub identity.Subject, st domain.Status, frozen, lifecycle bool) []domain.Action {
	out := []domain.Action{}
	if lifecycle {
		out = domain.AllowedActions(st)
	}
	if !frozen && authz.CanFreeze(sub) == nil && st.CanFreeze() {
		out = append(out, domain.ActFreeze)
	}
	return out
}

// Get returns a project the caller may read; id may be a UUID or a project code.
func (s *Service) Get(ctx context.Context, sub identity.Subject, ref string) (View, error) {
	p, err := s.load(ctx, ref)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, sub, p.State())
}

func (s *Service) load(ctx context.Context, ref string) (*domain.Project, error) {
	if domain.ValidCode(ref) {
		return s.Repo.GetByCode(ctx, ref)
	}
	id, err := kernel.ParseID(ref)
	if err != nil {
		return nil, kernel.Errf(kernel.CodeNotFound, "project not found")
	}
	return s.Repo.Get(ctx, id)
}

// ResolveID returns the id of the project named by a code or id, without a read check. Callers that filter
// by project apply their own visibility rule.
func (s *Service) ResolveID(ctx context.Context, ref string) (kernel.ID, error) {
	p, err := s.load(ctx, ref)
	if err != nil {
		var zero kernel.ID
		return zero, err
	}
	return p.ID(), nil
}

// List returns projects visible to the caller: membership or responsibility,
// never mere department membership (acceptance 5).
func (s *Service) List(ctx context.Context, sub identity.Subject, f ListFilter) (kernel.Page[domain.State], error) {
	if !sub.Active {
		return kernel.Page[domain.State]{}, kernel.Errf(kernel.CodeForbidden, "inactive subject")
	}
	f.VisibleTo = sub.UserID
	if sub.HasRole(identity.RoleAuditor) || sub.HasRole(identity.RolePlatformAdmin) {
		f.VisibleTo = ""
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	page, err := s.Repo.List(ctx, f)
	if err != nil || f.VisibleTo == "" {
		return page, err
	}
	// The SQL filter only narrows to projects the user is attached to; the same ABAC
	// rules as Get decide (external subjects, RESTRICTED, externally allowed roles).
	// A page may come back shorter than Limit; NextCursor stays correct.
	visible := page.Items[:0]
	for _, st := range page.Items {
		perms, err := s.Authz.Permissions(ctx, sub, st)
		if err != nil {
			return kernel.Page[domain.State]{}, err
		}
		if perms[authz.ProjectRead] {
			visible = append(visible, st)
		}
	}
	page.Items = visible
	return page, nil
}

// mutate loads a project, checks the permission and optimistic version, applies
// fn and saves state + events atomically.
func (s *Service) mutate(ctx context.Context, sub identity.Subject, ref string, perm authz.Permission,
	expectedVersion int64, fn func(ctx context.Context, p *domain.Project) error) (View, error) {
	var out View
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		p, err := s.load(ctx, ref)
		if err != nil {
			return err
		}
		if _, err := s.view(ctx, sub, p.State()); err != nil {
			return err
		}
		if err := s.Authz.Require(ctx, sub, perm, p.State()); err != nil {
			return err
		}
		if expectedVersion != 0 && expectedVersion != p.Version() {
			return kernel.Errf(kernel.CodeVersionMismatch, "project changed (version %d, you sent %d); reload and retry", p.Version(), expectedVersion)
		}
		before := p.Version()
		if err := fn(ctx, p); err != nil {
			return err
		}
		if len(p.PendingEvents()) > 0 {
			if err := s.Repo.Save(ctx, p, before); err != nil {
				return err
			}
		}
		// The change may have removed the caller's own access (e.g. handing over
		// their role): report the result without failing the committed change.
		if out, err = s.view(ctx, sub, p.State()); kernel.CodeOf(err) == kernel.CodeNotFound {
			out, err = View{State: p.State()}, nil
		}
		return err
	})
	return out, err
}

func (s *Service) UpdateDetails(ctx context.Context, sub identity.Subject, ref string, version int64, in domain.DetailsInput) (View, error) {
	if in.Type != nil {
		t, err := s.typeKey(ctx, *in.Type)
		if err != nil {
			return View{}, err
		}
		in.Type = &t
	}
	return s.mutate(ctx, sub, ref, authz.ProjectUpdate, version, func(ctx context.Context, p *domain.Project) error {
		return p.UpdateDetails(in, s.meta(ctx, sub, "details updated"))
	})
}

// Transition runs a lifecycle action that needs no approval. Actions that do
// (approve, reinstate, close, reopen) go through RequestChange.
func (s *Service) Transition(ctx context.Context, sub identity.Subject, ref string, version int64, a domain.Action, reason string) (View, error) {
	if k, governed := governedActions[a]; governed {
		return View{}, kernel.Errf(kernel.CodeApprovalRequired, "%s needs an approval: request change %q", a, k)
	}
	if a == domain.ActStartReview || a == domain.ActReturn {
		return s.reviewAction(ctx, sub, ref, version, a, reason)
	}
	return s.mutate(ctx, sub, ref, authz.ProjectLifecycle, version, func(ctx context.Context, p *domain.Project) error {
		from := p.Status()
		if err := p.Apply(a, s.meta(ctx, sub, reason)); err != nil {
			return err
		}
		if a == domain.ActSubmit { // a submitted proposal waits for a governance decision
			_, err := s.Approvals.Open(ctx, p.ID(), gdomain.KindProjectApproval, nil, s.meta(ctx, sub, "project proposal submitted"))
			return err
		}
		if leavesReview(from, p.Status()) { // a withdrawn or cancelled proposal no longer waits for its decision
			return s.Approvals.CancelPending(ctx, p.ID(), gdomain.KindProjectApproval, s.meta(ctx, sub, reason))
		}
		return nil
	})
}

// leavesReview reports whether a proposal left PROPOSED or UNDER_REVIEW for a state
// other than review. Approval execution never reaches this check: its approval is
// already decided, so there is no pending approval left to cancel.
func leavesReview(from, to domain.Status) bool {
	inReview := func(s domain.Status) bool { return s == domain.Proposed || s == domain.UnderReview }
	return inReview(from) && !inReview(to)
}

// governedActions maps actions that need an approval to their approval kind.
var governedActions = map[domain.Action]gdomain.Kind{
	domain.ActApprove: gdomain.KindProjectApproval, domain.ActReject: gdomain.KindProjectApproval,
	domain.ActReinstate: gdomain.KindReinstate, domain.ActClose: gdomain.KindClose, domain.ActReopen: gdomain.KindReopen,
}

// reviewAction: reviewers (approvers) start or return a review; separation of
// duties applies — the initiator never reviews their own proposal.
func (s *Service) reviewAction(ctx context.Context, sub identity.Subject, ref string, version int64, a domain.Action, reason string) (View, error) {
	var out View
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		p, err := s.load(ctx, ref)
		if err != nil {
			return err
		}
		if err := authz.CanDecideApproval(sub, identity.RoleApprover, p.State().Origin.InitiatorID); err != nil {
			return err
		}
		if version != 0 && version != p.Version() {
			return kernel.Errf(kernel.CodeVersionMismatch, "project changed; reload and retry")
		}
		before := p.Version()
		if err := p.Apply(a, s.meta(ctx, sub, reason)); err != nil {
			return err
		}
		if a == domain.ActReturn { // a returned proposal no longer waits for its decision
			if err := s.Approvals.CancelPending(ctx, p.ID(), gdomain.KindProjectApproval, s.meta(ctx, sub, reason)); err != nil {
				return err
			}
		}
		if err := s.Repo.Save(ctx, p, before); err != nil {
			return err
		}
		out = View{State: p.State()}
		return nil
	})
	return out, err
}

// RequestChange opens an approval for a governed change.
func (s *Service) RequestChange(ctx context.Context, sub identity.Subject, ref string, kind gdomain.Kind, payload map[string]any, reason string) (*gdomain.Approval, error) {
	if kind == gdomain.KindProjectApproval || kind == gdomain.KindExternalAccess {
		return nil, kernel.Errf(kernel.CodeValidation, "%s approvals are opened by their own workflow", kind)
	}
	if gdomain.IsLineage(kind) {
		return s.requestLineage(ctx, sub, ref, kind, payload, reason)
	}
	if kind == gdomain.KindClose {
		if err := s.refuseClosure(ctx, sub, ref, reason); err != nil {
			return nil, err
		}
	}
	var out *gdomain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		p, err := s.load(ctx, ref)
		if err != nil {
			return err
		}
		if _, err := s.view(ctx, sub, p.State()); err != nil {
			return err
		}
		if err := s.Authz.Require(ctx, sub, authz.GovernanceRequest, p.State()); err != nil {
			return err
		}
		if err := s.precheck(ctx, p, kind, payload); err != nil {
			return err
		}
		out, err = s.Approvals.Open(ctx, p.ID(), kind, payload, s.meta(ctx, sub, reason))
		return err
	})
	return out, err
}

// precheck validates a request early so approvers never approve an impossible change.
func (s *Service) precheck(ctx context.Context, p *domain.Project, kind gdomain.Kind, payload map[string]any) error {
	clone := domain.Rehydrate(p.State())
	m := kernel.Meta{Actor: kernel.Actor{Service: "precheck"}, Now: s.Clock.Now(), Reason: "precheck", ApprovalRef: "precheck"}
	return s.apply(ctx, clone, kind, payload, m)
}

// ExecuteApproval applies an approved project change (registered as a governance executor).
func (s *Service) ExecuteApproval(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	if gdomain.IsLineage(a.Kind) {
		return s.executeLineage(ctx, a, m)
	}
	p, err := s.Repo.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	before := p.Version()
	if m.Reason == "" {
		m.Reason = a.Reason
	}
	if a.Kind == gdomain.KindClose {
		// Checked again at execution: the state may have changed since the request. Decide has not saved
		// the approval yet, so the only write in this unit of work is the refusal: committed through
		// CommitErr, the approval stays pending.
		items, blocking, err := s.evaluateClosure(ctx, p, a.ID)
		if err != nil {
			return err
		}
		if len(blocking) > 0 {
			if err := s.journalRefusal(ctx, m, p.ID(), items, blocking); err != nil {
				return err
			}
			return &kernel.CommitErr{Err: kernel.Errf(kernel.CodeConflict, "closure checklist blocks the close: %s", strings.Join(blocking, ", "))}
		}
		p.NoteEvent(domain.EvClosureChecklist, map[string]any{"items": items}, m)
	}
	if err := s.apply(ctx, p, a.Kind, a.Payload, m); err != nil {
		return err
	}
	return s.Repo.Save(ctx, p, before)
}

// RejectApproval applies the effect of a rejected decision (only project proposals have one).
func (s *Service) RejectApproval(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	if a.Kind != gdomain.KindProjectApproval {
		return nil
	}
	p, err := s.Repo.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	before := p.Version()
	if p.Status() == domain.Proposed {
		if err := p.Apply(domain.ActStartReview, m); err != nil {
			return err
		}
	}
	if err := p.Apply(domain.ActReject, m); err != nil {
		return err
	}
	return s.Repo.Save(ctx, p, before)
}

func (s *Service) apply(ctx context.Context, p *domain.Project, kind gdomain.Kind, payload map[string]any, m kernel.Meta) error {
	str := func(k string) string { v, _ := payload[k].(string); return v }
	switch kind {
	case gdomain.KindProjectApproval:
		if p.Status() == domain.Proposed {
			if err := p.Apply(domain.ActStartReview, m); err != nil {
				return err
			}
		}
		return p.Apply(domain.ActApprove, m)
	case gdomain.KindReinstate:
		return p.Apply(domain.ActReinstate, m)
	case gdomain.KindClose:
		return p.Apply(domain.ActClose, m)
	case gdomain.KindReopen:
		return p.Apply(domain.ActReopen, m)
	case gdomain.KindClassification:
		if err := s.requireActive(ctx, ClassificationCatalog, strings.ToUpper(str("classification"))); err != nil {
			return err
		}
		return p.Reclassify(str("classification"), m)
	case gdomain.KindUnfreeze:
		return p.Unfreeze(m)
	case gdomain.KindPrimaryDepartment:
		d, err := s.Directory.Department(ctx, kernel.ExternalRef(str("department_id")))
		if err != nil {
			return err
		}
		// Checked here so both the request precheck and the approval execution refuse it.
		participating, err := s.Participations.Overlaps(ctx, p.ID(), d.ID, m.Now, nil)
		if err != nil {
			return err
		}
		if participating {
			return kernel.Errf(kernel.CodeConflict, "department %s participates in this project; it cannot become the primary department", d.ID)
		}
		return p.ChangePrimaryDepartment(d.ID, d.OrgID, m)
	}
	return kernel.Errf(kernel.CodeValidation, "kind %s is not a project change", kind)
}

// ChangeResponsibility hands over sponsor, manager or technical lead.
func (s *Service) ChangeResponsibility(ctx context.Context, sub identity.Subject, ref string, version int64, r domain.Responsibility, to kernel.ExternalRef, reason string) (View, error) {
	if to != "" {
		u, err := s.Directory.User(ctx, to)
		if err != nil {
			return View{}, err
		}
		if !u.Active || u.Relationship != string(identity.Internal) {
			return View{}, kernel.Errf(kernel.CodeValidation, "responsibilities go to active internal users")
		}
	}
	return s.mutate(ctx, sub, ref, authz.MembersManage, version, func(ctx context.Context, p *domain.Project) error {
		// A responsibility confers its catalog role on the person named, so the grant rules apply (SEC-2).
		if to != "" {
			roles, err := s.Authz.Catalog.Roles(ctx)
			if err != nil {
				return err
			}
			role, ok := roles[string(r)]
			if !ok {
				return kernel.Errf(kernel.CodeValidation, "no role %s in the catalog", r)
			}
			if err := s.Authz.CanGrant(ctx, sub, to, role, p.State()); err != nil {
				return err
			}
		}
		return p.ChangeResponsibility(r, to, s.meta(ctx, sub, reason))
	})
}

// Freeze places a governance freeze; only platform approvers/admins may.
func (s *Service) Freeze(ctx context.Context, sub identity.Subject, ref string, version int64, reason string) (View, error) {
	if err := authz.CanFreeze(sub); err != nil {
		return View{}, err
	}
	var out View
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		p, err := s.load(ctx, ref)
		if err != nil {
			return err
		}
		if version != p.Version() {
			return kernel.Errf(kernel.CodeVersionMismatch, "project changed (version %d, you sent %d); reload and retry", p.Version(), version)
		}
		before := p.Version()
		if err := p.Freeze(s.meta(ctx, sub, reason)); err != nil {
			return err
		}
		if err := s.Repo.Save(ctx, p, before); err != nil {
			return err
		}
		out = View{State: p.State()}
		return nil
	})
	return out, err
}

// History returns the project's journal (members, approvals and project events).
func (s *Service) History(ctx context.Context, sub identity.Subject, ref, cursor string, limit int) (kernel.Page[kernel.Event], error) {
	p, err := s.readable(ctx, sub, ref, authz.HistoryRead)
	if err != nil {
		return kernel.Page[kernel.Event]{}, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.Events.ProjectEvents(ctx, p.ID, cursor, limit)
}

// StateAt reconstructs the project record as it was at instant at (acceptance 19).
func (s *Service) StateAt(ctx context.Context, sub identity.Subject, ref string, at time.Time) (domain.State, error) {
	p, err := s.readable(ctx, sub, ref, authz.HistoryRead)
	if err != nil {
		return domain.State{}, err
	}
	return s.Repo.StateAt(ctx, p.ID, at)
}

// Event returns one journal event if the caller may read its project's history.
func (s *Service) Event(ctx context.Context, sub identity.Subject, id kernel.ID) (kernel.Event, error) {
	ev, err := s.Events.Event(ctx, id)
	if err != nil {
		return kernel.Event{}, err
	}
	if _, err := s.readable(ctx, sub, ev.ProjectID.String(), authz.HistoryRead); err != nil {
		return kernel.Event{}, kernel.Errf(kernel.CodeNotFound, "event not found")
	}
	return ev, nil
}

func (s *Service) readable(ctx context.Context, sub identity.Subject, ref string, perm authz.Permission) (domain.State, error) {
	p, err := s.load(ctx, ref)
	if err != nil {
		return domain.State{}, err
	}
	if _, err := s.view(ctx, sub, p.State()); err != nil {
		return domain.State{}, err
	}
	return p.State(), s.Authz.Require(ctx, sub, perm, p.State())
}
