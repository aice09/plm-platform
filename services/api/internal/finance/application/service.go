// Package application holds Finance use cases: budget change requests and cost
// allocation requests, both governed. Their approval executors apply the change
// in the decision's transaction; a rejected or failed change leaves nothing behind.
package application

import (
	"context"
	"encoding/json"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	fdomain "github.com/aice09/plm-platform/services/api/internal/finance/domain"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Repository persists budgets and allocation plans. Writes join the caller's
// unit of work, including journal and outbox rows.
type Repository interface {
	// Budget returns the project's budget with all versions, or nil. Locked inside a unit of work.
	Budget(ctx context.Context, projectID kernel.ID) (*fdomain.Budget, error)
	// SaveBudget inserts a new budget (expectedVersion 0) or stores the appended version.
	SaveBudget(ctx context.Context, b *fdomain.Budget, expectedVersion int64) error
	// Allocations returns the lines in effect at instant at, ordered by cost center and department.
	Allocations(ctx context.Context, projectID kernel.ID, at time.Time) ([]fdomain.Allocation, error)
	// ReplacePlan closes the plan in effect at p.ValidFrom and stores p.
	ReplacePlan(ctx context.Context, p *fdomain.Plan) error
}

// ProjectReader is the narrow view of projects finance needs.
type ProjectReader interface {
	Get(ctx context.Context, id kernel.ID) (*pdomain.Project, error)
}

// ApprovalOpener opens a governed request; governance enforces one pending request per kind and project.
type ApprovalOpener interface {
	Open(ctx context.Context, projectID kernel.ID, kind gdomain.Kind, payload map[string]any, m kernel.Meta) (*gdomain.Approval, error)
}

type Service struct {
	UoW       kernel.UnitOfWork
	Repo      Repository
	Projects  ProjectReader
	Directory organization.Directory
	Authz     *authz.Authorizer
	Approvals ApprovalOpener
	Clock     kernel.Clock
}

// BudgetView is the budget as of an instant: its current version and the versions in effect.
type BudgetView struct {
	ProjectID kernel.ID               `json:"project_id"`
	AsOf      time.Time               `json:"as_of"`
	BudgetID  *kernel.ID              `json:"budget_id,omitempty"`
	Currency  string                  `json:"currency,omitempty"`
	Current   *fdomain.BudgetVersion  `json:"current,omitempty"`
	Versions  []fdomain.BudgetVersion `json:"versions"`
}

// BudgetChangeInput is a request to set a new budget amount.
type BudgetChangeInput struct {
	AmountMinor      int64
	Currency         string
	BaseVersion      int
	ImpactAssessment string
	Reason           string
}

// AllocationLineInput is one requested share of a cost allocation.
type AllocationLineInput struct {
	CostCenter   string
	DepartmentID kernel.ExternalRef
	BasisPoints  int
}

// AllocationInput is a request to replace the project's cost allocation.
type AllocationInput struct {
	Lines  []AllocationLineInput
	Reason string
}

// Approval payloads are stored as jsonb and read back as generic maps, so integers
// travel as decimal strings and are parsed back exactly (no float64 money).
type budgetPayload struct {
	AmountMinor      int64  `json:"amount_minor,string"`
	Currency         string `json:"currency"`
	BaseVersion      int    `json:"base_version,string"`
	PreviousAmount   int64  `json:"previous_amount_minor,string"`
	DeltaMinor       int64  `json:"delta_minor,string"`
	ImpactAssessment string `json:"impact_assessment"`
}

type costLinePayload struct {
	CostCenter     string `json:"cost_center"`
	OrganizationID string `json:"organization_id"`
	DepartmentID   string `json:"department_id"`
	BasisPoints    int    `json:"basis_points,string"`
}

type allocationPayload struct {
	Lines []costLinePayload `json:"lines"`
}

func (s *Service) meta(ctx context.Context, sub identity.Subject, reason string) kernel.Meta {
	return kernel.Meta{Actor: sub.Actor(), Now: s.Clock.Now(), Reason: reason, CorrelationID: kernel.CorrelationID(ctx)}
}

// project loads the project and checks perm on it. An unreadable project is not found, never forbidden.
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

// mutable refuses changes under a governance freeze or in a state that cannot change.
func mutable(st pdomain.State) error {
	if st.GovernanceFrozen {
		return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", st.FreezeReason)
	}
	if !st.Status.Editable() {
		return kernel.Errf(kernel.CodeInvalidTransition, "project is %s; finance cannot change", st.Status)
	}
	return nil
}

// Budget returns the budget as of an instant (now when at is nil).
func (s *Service) Budget(ctx context.Context, sub identity.Subject, projectID kernel.ID, at *time.Time) (BudgetView, error) {
	if _, err := s.project(ctx, sub, projectID, authz.FinanceRead); err != nil {
		return BudgetView{}, err
	}
	t := s.Clock.Now()
	if at != nil {
		t = *at
	}
	b, err := s.Repo.Budget(ctx, projectID)
	if err != nil {
		return BudgetView{}, err
	}
	view := BudgetView{ProjectID: projectID, AsOf: t, Versions: []fdomain.BudgetVersion{}}
	if b == nil {
		return view, nil
	}
	view.BudgetID, view.Currency = &b.ID, b.Currency
	view.Versions = b.VersionsAt(t)
	if n := len(view.Versions); n > 0 {
		view.Current = &view.Versions[n-1]
	}
	return view, nil
}

// RequestBudgetChange opens a budget.change approval. The change is validated now
// so approvers never approve an impossible amount; it is applied only on approval.
func (s *Service) RequestBudgetChange(ctx context.Context, sub identity.Subject, projectID kernel.ID, in BudgetChangeInput) (*gdomain.Approval, error) {
	var out *gdomain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		st, err := s.project(ctx, sub, projectID, authz.FinanceRequest)
		if err != nil {
			return err
		}
		if err := mutable(st); err != nil {
			return err
		}
		b, err := s.Repo.Budget(ctx, projectID)
		if err != nil {
			return err
		}
		c := fdomain.Change{AmountMinor: in.AmountMinor, Currency: in.Currency, BaseVersion: in.BaseVersion,
			ImpactAssessment: in.ImpactAssessment}
		probe := s.meta(ctx, sub, in.Reason)
		probe.ApprovalRef = "pending"
		var previous int64
		if b == nil {
			_, err = fdomain.Originate(projectID, c, probe)
		} else {
			previous = b.Current().AmountMinor
			err = b.Revise(c, probe) // on a loaded copy that is never saved
		}
		if err != nil {
			return err
		}
		payload, err := toPayload(budgetPayload{AmountMinor: in.AmountMinor, Currency: in.Currency, BaseVersion: in.BaseVersion,
			PreviousAmount: previous, DeltaMinor: in.AmountMinor - previous, ImpactAssessment: in.ImpactAssessment})
		if err != nil {
			return err
		}
		out, err = s.Approvals.Open(ctx, projectID, gdomain.KindBudgetChange, payload, s.meta(ctx, sub, in.Reason))
		return err
	})
	return out, err
}

// Allocations returns the cost allocation lines in effect at instant at (now when nil).
func (s *Service) Allocations(ctx context.Context, sub identity.Subject, projectID kernel.ID, at *time.Time) ([]fdomain.Allocation, error) {
	if _, err := s.project(ctx, sub, projectID, authz.FinanceRead); err != nil {
		return nil, err
	}
	t := s.Clock.Now()
	if at != nil {
		t = *at
	}
	return s.Repo.Allocations(ctx, projectID, t)
}

// RequestAllocation opens a finance.cost_allocation approval for a complete plan.
func (s *Service) RequestAllocation(ctx context.Context, sub identity.Subject, projectID kernel.ID, in AllocationInput) (*gdomain.Approval, error) {
	var out *gdomain.Approval
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		st, err := s.project(ctx, sub, projectID, authz.FinanceRequest)
		if err != nil {
			return err
		}
		if err := mutable(st); err != nil {
			return err
		}
		// Directory lookup only after authz, so callers without access learn nothing about departments.
		payload := allocationPayload{Lines: make([]costLinePayload, 0, len(in.Lines))}
		domainLines := make([]fdomain.Line, 0, len(in.Lines))
		for _, l := range in.Lines {
			dept, err := s.Directory.Department(ctx, l.DepartmentID)
			if err != nil {
				return err
			}
			if !dept.Active {
				return kernel.Errf(kernel.CodeValidation, "department %s is not active", dept.ID)
			}
			domainLines = append(domainLines, fdomain.Line{CostCenter: l.CostCenter, OrganizationID: dept.OrgID,
				DepartmentID: dept.ID, BasisPoints: l.BasisPoints})
			payload.Lines = append(payload.Lines, costLinePayload{CostCenter: l.CostCenter, OrganizationID: string(dept.OrgID),
				DepartmentID: string(dept.ID), BasisPoints: l.BasisPoints})
		}
		probe := s.meta(ctx, sub, in.Reason)
		probe.ApprovalRef = "pending"
		if _, err := fdomain.NewPlan(projectID, domainLines, probe); err != nil {
			return err
		}
		raw, err := toPayload(payload)
		if err != nil {
			return err
		}
		out, err = s.Approvals.Open(ctx, projectID, gdomain.KindCostAllocation, raw, s.meta(ctx, sub, in.Reason))
		return err
	})
	return out, err
}

// ExecuteApproval applies an approved finance change (governance executor). It runs in
// the decision's transaction and re-validates against the state at approval time.
func (s *Service) ExecuteApproval(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	m.Reason = a.Reason // the requester's reason describes the change; the decision reason stays on the approval
	switch a.Kind {
	case gdomain.KindBudgetChange:
		return s.executeBudget(ctx, a, m)
	case gdomain.KindCostAllocation:
		return s.executeAllocation(ctx, a, m)
	}
	return kernel.Errf(kernel.CodeValidation, "kind %s is not a finance change", a.Kind)
}

// RejectApproval has no effect: a rejected finance change simply does not happen.
func (s *Service) RejectApproval(context.Context, *gdomain.Approval, kernel.Meta) error { return nil }

func (s *Service) executeBudget(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	var p budgetPayload
	if err := fromPayload(a.Payload, &p); err != nil {
		return err
	}
	pr, err := s.Projects.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	if err := mutable(pr.State()); err != nil {
		return err
	}
	b, err := s.Repo.Budget(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	var expected int64
	base := 0
	if b != nil {
		expected, base = b.Version, b.Current().VersionNo
	}
	if p.BaseVersion != base {
		return kernel.Errf(kernel.CodeConflict, "the budget changed since the request (now version %d); submit it again", base)
	}
	c := fdomain.Change{AmountMinor: p.AmountMinor, Currency: p.Currency, BaseVersion: p.BaseVersion, ImpactAssessment: p.ImpactAssessment}
	if b == nil {
		if b, err = fdomain.Originate(a.ProjectID, c, m); err != nil {
			return err
		}
	} else if err := b.Revise(c, m); err != nil {
		return err
	}
	return s.Repo.SaveBudget(ctx, b, expected)
}

func (s *Service) executeAllocation(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	var p allocationPayload
	if err := fromPayload(a.Payload, &p); err != nil {
		return err
	}
	pr, err := s.Projects.Get(ctx, a.ProjectID)
	if err != nil {
		return err
	}
	if err := mutable(pr.State()); err != nil {
		return err
	}
	lines := make([]fdomain.Line, 0, len(p.Lines))
	for _, l := range p.Lines {
		dept, err := s.Directory.Department(ctx, kernel.ExternalRef(l.DepartmentID))
		if err != nil {
			return err
		}
		if !dept.Active || string(dept.OrgID) != l.OrganizationID {
			return kernel.Errf(kernel.CodeValidation, "department %s changed since the request; submit it again", dept.ID)
		}
		lines = append(lines, fdomain.Line{CostCenter: l.CostCenter, OrganizationID: dept.OrgID,
			DepartmentID: dept.ID, BasisPoints: l.BasisPoints})
	}
	plan, err := fdomain.NewPlan(a.ProjectID, lines, m)
	if err != nil {
		return err
	}
	return s.Repo.ReplacePlan(ctx, plan)
}

func toPayload(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	return out, json.Unmarshal(raw, &out)
}

func fromPayload(in map[string]any, v any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return kernel.Errf(kernel.CodeValidation, "approval payload is not valid")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return kernel.Errf(kernel.CodeValidation, "approval payload is not valid")
	}
	return nil
}
