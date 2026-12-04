package domain

import (
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// WholeBasisPoints is 100% of a project's cost (1 basis point = 0.01%).
const WholeBasisPoints = 10000

const maxCostCenter = 64

// MaxLinesPerPlan caps a plan's lines. ADR-0014 records it as a conservative assumption; the database enforces the same cap.
const MaxLinesPerPlan = 50

// Line allocates a share of the project's cost to one cost center and department.
// The organization is recorded from the directory when the plan is approved.
type Line struct {
	CostCenter     string             `json:"cost_center"`
	OrganizationID kernel.ExternalRef `json:"organization_id"`
	DepartmentID   kernel.ExternalRef `json:"department_id"`
	BasisPoints    int                `json:"basis_points"`
}

// Allocation is one recorded line with the validity of its plan. Rows are
// never changed; a later plan closes the earlier one.
type Allocation struct {
	PlanID         kernel.ID          `json:"plan_id"`
	CostCenter     string             `json:"cost_center"`
	OrganizationID kernel.ExternalRef `json:"organization_id"`
	DepartmentID   kernel.ExternalRef `json:"department_id"`
	BasisPoints    int                `json:"basis_points"`
	ValidFrom      time.Time          `json:"valid_from"`
	ValidUntil     *time.Time         `json:"valid_until,omitempty"`
	ApprovalRef    string             `json:"approval_ref"`
	SetBy          kernel.ExternalRef `json:"set_by"`
	Reason         string             `json:"reason"`
}

// Plan is a complete split of a project's cost, effective from ValidFrom until a
// later plan replaces it. Its lines always total 100%.
type Plan struct {
	ID          kernel.ID
	ProjectID   kernel.ID
	ValidFrom   time.Time
	ApprovalRef string
	SetBy       kernel.ExternalRef
	Reason      string
	Lines       []Line

	pending []kernel.Event
}

func (p *Plan) PendingEvents() []kernel.Event { return p.pending }
func (p *Plan) ClearEvents()                  { p.pending = nil }

// NewPlan validates a plan and records its event. Duplicate cost center and
// department pairs and totals other than 100% are refused.
func NewPlan(projectID kernel.ID, lines []Line, m kernel.Meta) (*Plan, error) {
	switch {
	case len(lines) == 0:
		return nil, kernel.Errf(kernel.CodeValidation, "a cost allocation needs at least one line")
	case len(lines) > MaxLinesPerPlan:
		return nil, kernel.Errf(kernel.CodeValidation, "a cost allocation plan allows at most %d lines", MaxLinesPerPlan)
	case strings.TrimSpace(m.Reason) == "":
		return nil, kernel.Errf(kernel.CodeValidation, "a reason is required")
	case m.ApprovalRef == "":
		return nil, kernel.Errf(kernel.CodeApprovalRequired, "a cost allocation requires an approval")
	}
	seen := map[string]bool{}
	total := 0
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		cc := strings.TrimSpace(l.CostCenter)
		switch {
		case cc == "" || len(cc) > maxCostCenter:
			return nil, kernel.Errf(kernel.CodeValidation, "cost center is required (max %d characters)", maxCostCenter)
		case l.OrganizationID == "" || l.DepartmentID == "":
			return nil, kernel.Errf(kernel.CodeValidation, "each line needs a department and its organization")
		case l.BasisPoints < 1 || l.BasisPoints > WholeBasisPoints:
			return nil, kernel.Errf(kernel.CodeValidation, "each share must be between 1 and %d basis points", WholeBasisPoints)
		}
		key := cc + "\x00" + string(l.DepartmentID)
		if seen[key] {
			return nil, kernel.Errf(kernel.CodeValidation, "cost center %s appears twice for department %s", cc, l.DepartmentID)
		}
		seen[key] = true
		total += l.BasisPoints
		l.CostCenter = cc
		out = append(out, l)
	}
	if total != WholeBasisPoints {
		return nil, kernel.Errf(kernel.CodeValidation, "the shares must total %d basis points (100%%), got %d", WholeBasisPoints, total)
	}
	p := &Plan{ID: kernel.NewID(), ProjectID: projectID, ValidFrom: m.Now, ApprovalRef: m.ApprovalRef,
		SetBy: m.Actor.UserID, Reason: m.Reason, Lines: out}
	p.pending = append(p.pending, m.NewEvent(AllocationAggregate, p.ID, projectID, EvCostAllocationChanged,
		map[string]any{"plan_id": p.ID, "lines": p.Lines}))
	return p, nil
}
