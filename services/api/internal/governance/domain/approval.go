// Package domain is the Governance and Approvals bounded context. Every
// material change that needs a decision is an Approval: requested, decided
// step by step by eligible approvers (separation of duties), then executed
// exactly once after its last step.
package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "approval"

const (
	EvRequested    = "approval_requested"
	EvStepRecorded = "approval_step_recorded" // an approve that does not finish the approval
	EvDecided      = "approval_decided"       // the final decision: approved or rejected
	EvCancelled    = "approval_cancelled"
	EvExecuted     = "approval_executed"
)

// Kind names the governed change. Policies (who decides, in which steps) are keyed by kind.
type Kind string

const (
	KindProjectApproval       Kind = "project.approval"           // UNDER_REVIEW -> APPROVED/REJECTED
	KindReinstate             Kind = "project.reinstate"          // SUSPENDED -> ACTIVE
	KindClose                 Kind = "project.close"              // CLOSING -> CLOSED
	KindReopen                Kind = "project.reopen"             // CLOSED -> ACTIVE
	KindPrimaryDepartment     Kind = "project.primary_department" // payload: department_id
	KindClassification        Kind = "project.classification"     // payload: classification
	KindUnfreeze              Kind = "project.unfreeze"
	KindExternalAccess        Kind = "membership.external_access" // payload: membership request
	KindCrossOrgParticipation Kind = "participation.cross_org"    // payload: department and validity of a cross-organization join
	KindBudgetChange          Kind = "finance.budget_change"      // payload: proposed budget amount and impact assessment
	KindCostAllocation        Kind = "finance.cost_allocation"    // payload: cost center lines totalling 100%
	KindSplit                 Kind = "project.split"              // payload: child_ids; the project is the source (spec 12)
	KindMerge                 Kind = "project.merge"              // payload: predecessor_ids; the project is the survivor
	KindSpinOff               Kind = "project.spin_off"           // payload: child_ids (one); the project is the parent
)

var Kinds = []Kind{KindProjectApproval, KindReinstate, KindClose, KindReopen, KindPrimaryDepartment,
	KindClassification, KindUnfreeze, KindExternalAccess, KindCrossOrgParticipation, KindBudgetChange, KindCostAllocation,
	KindSplit, KindMerge, KindSpinOff}

// ProjectIDsKey is the payload key that lists every project a change involves, the anchor included.
// Approvals of lineage kinds set it, so the other projects see the pending change and decide under SoD.
const ProjectIDsKey = "project_ids"

// IsLineage reports whether k changes project lineage (spec section 12). Such approvals involve several projects.
func IsLineage(k Kind) bool { return k == KindSplit || k == KindMerge || k == KindSpinOff }

// InvolvedProjectIDs returns the projects named by a payload under ProjectIDsKey, accepting both the
// in-memory form ([]string) and the form loaded from JSON ([]any). Malformed entries are skipped:
// the application validated them when the approval was opened.
func InvolvedProjectIDs(payload map[string]any) []kernel.ID {
	var out []kernel.ID
	add := func(v any) {
		if s, ok := v.(string); ok {
			if id, err := kernel.ParseID(s); err == nil {
				out = append(out, id)
			}
		}
	}
	switch v := payload[ProjectIDsKey].(type) {
	case []string:
		for _, s := range v {
			add(s)
		}
	case []any:
		for _, s := range v {
			add(s)
		}
	}
	return out
}

// Limits of a policy. The steps of one approval are sequential.
const (
	MaxSteps  = 5
	MaxQuorum = 10
)

// DecisionRoles are the platform roles that may decide a step. Each is an explicit
// decision right: adding one is a code change and a review, never a policy edit (threat model T-26).
// plm-auditor is read-only and plm-admin administers policies, so neither appears here.
var DecisionRoles = []string{"plm-approver", "plm-security"}

// Step is one ordered decision of a policy: quorum distinct holders of Role must approve it.
type Step struct {
	Role   string `json:"role"`
	Quorum int    `json:"quorum"`
}

// ValidateSteps checks a policy: its shape, and that every step role is a decision role.
func ValidateSteps(steps []Step) error {
	if len(steps) < 1 || len(steps) > MaxSteps {
		return kernel.Errf(kernel.CodeValidation, "a policy has 1 to %d steps", MaxSteps)
	}
	for i, s := range steps {
		if !slices.Contains(DecisionRoles, s.Role) {
			return kernel.Errf(kernel.CodeValidation, "step %d: %q cannot decide approvals (allowed: %v)", i+1, s.Role, DecisionRoles)
		}
		if s.Quorum < 1 || s.Quorum > MaxQuorum {
			return kernel.Errf(kernel.CodeValidation, "step %d: quorum must be between 1 and %d", i+1, MaxQuorum)
		}
	}
	return nil
}

type Status string

const (
	Pending   Status = "PENDING"
	Approved  Status = "APPROVED"
	Rejected  Status = "REJECTED"
	Cancelled Status = "CANCELLED"
	Executed  Status = "EXECUTED"
)

// Decision is one person's decision on one step of an approval.
type Decision struct {
	Step      int                `json:"step"`
	DecidedBy kernel.ExternalRef `json:"decided_by"`
	Decision  string             `json:"decision"` // APPROVE or REJECT
	Reason    string             `json:"reason"`
	DecidedAt time.Time          `json:"decided_at"`
}

type Approval struct {
	ID             kernel.ID          `json:"id"`
	ProjectID      kernel.ID          `json:"project_id"`
	Kind           Kind               `json:"kind"`
	Status         Status             `json:"status"`
	Payload        map[string]any     `json:"payload"`
	Reason         string             `json:"reason"`
	RequiredRole   string             `json:"required_role"` // role of the current step
	Steps          []Step             `json:"steps"`
	CurrentStep    int                `json:"current_step"` // 1-based
	RequestedBy    kernel.ExternalRef `json:"requested_by"`
	RequestedAt    time.Time          `json:"requested_at"`
	DecidedBy      kernel.ExternalRef `json:"decided_by,omitempty"`
	DecidedAt      *time.Time         `json:"decided_at,omitempty"`
	DecisionReason string             `json:"decision_reason,omitempty"`
	ExecutedAt     *time.Time         `json:"executed_at,omitempty"`
	Version        int64              `json:"version"`
	// Decisions is loaded for a single approval; list views leave it empty.
	Decisions []Decision `json:"decisions,omitempty"`

	pending    []kernel.Event
	newDecided []Decision
}

func (a *Approval) PendingEvents() []kernel.Event { return a.pending }
func (a *Approval) ClearEvents()                  { a.pending = nil }

// NewDecisions returns the decisions made since the approval was loaded or last saved.
func (a *Approval) NewDecisions() []Decision { return a.newDecided }
func (a *Approval) ClearDecisions()          { a.newDecided = nil }

func (a *Approval) record(m kernel.Meta, typ string, payload any) {
	ev := m.NewEvent(AggregateType, a.ID, a.ProjectID, typ, payload)
	ev.ApprovalRef = a.ID.String()
	a.pending = append(a.pending, ev)
}

// Request opens a pending approval with the policy steps it is decided by.
func Request(projectID kernel.ID, kind Kind, payload map[string]any, steps []Step, m kernel.Meta) (*Approval, error) {
	if !slices.Contains(Kinds, kind) {
		return nil, kernel.Errf(kernel.CodeValidation, "unknown approval kind %q", kind)
	}
	if strings.TrimSpace(m.Reason) == "" {
		return nil, kernel.Errf(kernel.CodeValidation, "a request needs a reason")
	}
	if err := ValidateSteps(steps); err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	a := &Approval{ID: kernel.NewID(), ProjectID: projectID, Kind: kind, Status: Pending, Payload: payload,
		Reason: m.Reason, RequiredRole: steps[0].Role, Steps: slices.Clone(steps), CurrentStep: 1,
		RequestedBy: m.Actor.UserID, RequestedAt: m.Now, Version: 1}
	a.record(m, EvRequested, map[string]any{"kind": kind, "payload": payload, "required_role": a.RequiredRole,
		"steps": steps})
	return a, nil
}

// Decide records a decision on the current step. Eligibility (role, separation of duties
// against the requester and initiator) is checked by the application layer before calling this.
//
// A rejection ends the approval. An approval counts toward the quorum of the current step;
// when the quorum is met the next step opens, and only when the last step is met does the
// approval become Approved. The caller executes the change exactly when Status is Approved.
func (a *Approval) Decide(approve bool, m kernel.Meta) error {
	if a.Status != Pending {
		return kernel.Errf(kernel.CodeInvalidTransition, "approval is already %s", a.Status)
	}
	if !approve && strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a rejection needs a reason")
	}
	for _, d := range a.Decisions {
		if d.DecidedBy == m.Actor.UserID {
			return kernel.Errf(kernel.CodeForbidden, "separation of duties: you already decided this approval")
		}
	}
	at := m.Now
	d := Decision{Step: a.CurrentStep, DecidedBy: m.Actor.UserID, Decision: "REJECT", Reason: m.Reason, DecidedAt: at}
	if approve {
		d.Decision = "APPROVE"
	}
	a.Decisions = append(a.Decisions, d)
	a.newDecided = append(a.newDecided, d)
	a.Version++

	if !approve {
		a.Status = Rejected
		a.DecidedBy, a.DecidedAt, a.DecisionReason = m.Actor.UserID, &at, m.Reason
		a.record(m, EvDecided, map[string]any{"decision": a.Status, "step": a.CurrentStep})
		return nil
	}
	step, count := a.CurrentStep, a.approvalsOf(a.CurrentStep)
	quorum := a.Steps[a.CurrentStep-1].Quorum
	if count < quorum {
		a.record(m, EvStepRecorded, map[string]any{"step": step, "approvals": count, "quorum": quorum})
		return nil
	}
	if a.CurrentStep < len(a.Steps) {
		a.CurrentStep++
		a.RequiredRole = a.Steps[a.CurrentStep-1].Role
		a.record(m, EvStepRecorded, map[string]any{"step": step, "approvals": count, "quorum": quorum,
			"next_step": a.CurrentStep, "required_role": a.RequiredRole})
		return nil
	}
	a.Status = Approved
	a.DecidedBy, a.DecidedAt, a.DecisionReason = m.Actor.UserID, &at, m.Reason
	a.record(m, EvDecided, map[string]any{"decision": a.Status, "step": step})
	return nil
}

func (a *Approval) approvalsOf(step int) int {
	n := 0
	for _, d := range a.Decisions {
		if d.Step == step && d.Decision == "APPROVE" {
			n++
		}
	}
	return n
}

// Cancel withdraws a pending request (by its requester).
func (a *Approval) Cancel(m kernel.Meta) error {
	if a.Status != Pending {
		return kernel.Errf(kernel.CodeInvalidTransition, "approval is already %s", a.Status)
	}
	a.Status = Cancelled
	a.Version++
	a.record(m, EvCancelled, map[string]any{})
	return nil
}

// MarkExecuted records that the approved change was applied (exactly once).
func (a *Approval) MarkExecuted(m kernel.Meta) error {
	if a.Status != Approved {
		return kernel.Errf(kernel.CodeInvalidTransition, "only approved changes can be executed (is %s)", a.Status)
	}
	at := m.Now
	a.Status, a.ExecutedAt = Executed, &at
	a.Version++
	a.record(m, EvExecuted, map[string]any{})
	return nil
}
