// Package domain is the Governance and Approvals bounded context. Every
// material change that needs a decision is an Approval: requested, decided by
// an eligible approver (separation of duties), then executed exactly once.
package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "approval"

const (
	EvRequested = "approval_requested"
	EvDecided   = "approval_decided"
	EvCancelled = "approval_cancelled"
	EvExecuted  = "approval_executed"
)

// Kind names the governed change. Policies (who decides) are keyed by kind.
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
)

var Kinds = []Kind{KindProjectApproval, KindReinstate, KindClose, KindReopen, KindPrimaryDepartment,
	KindClassification, KindUnfreeze, KindExternalAccess, KindCrossOrgParticipation, KindBudgetChange, KindCostAllocation}

type Status string

const (
	Pending   Status = "PENDING"
	Approved  Status = "APPROVED"
	Rejected  Status = "REJECTED"
	Cancelled Status = "CANCELLED"
	Executed  Status = "EXECUTED"
)

type Approval struct {
	ID             kernel.ID          `json:"id"`
	ProjectID      kernel.ID          `json:"project_id"`
	Kind           Kind               `json:"kind"`
	Status         Status             `json:"status"`
	Payload        map[string]any     `json:"payload"`
	Reason         string             `json:"reason"`
	RequiredRole   string             `json:"required_role"`
	RequestedBy    kernel.ExternalRef `json:"requested_by"`
	RequestedAt    time.Time          `json:"requested_at"`
	DecidedBy      kernel.ExternalRef `json:"decided_by,omitempty"`
	DecidedAt      *time.Time         `json:"decided_at,omitempty"`
	DecisionReason string             `json:"decision_reason,omitempty"`
	ExecutedAt     *time.Time         `json:"executed_at,omitempty"`
	Version        int64              `json:"version"`

	pending []kernel.Event
}

func (a *Approval) PendingEvents() []kernel.Event { return a.pending }
func (a *Approval) ClearEvents()                  { a.pending = nil }

func (a *Approval) record(m kernel.Meta, typ string, payload any) {
	ev := m.NewEvent(AggregateType, a.ID, a.ProjectID, typ, payload)
	ev.ApprovalRef = a.ID.String()
	a.pending = append(a.pending, ev)
}

// Request opens a pending approval.
func Request(projectID kernel.ID, kind Kind, payload map[string]any, requiredRole string, m kernel.Meta) (*Approval, error) {
	if !slices.Contains(Kinds, kind) {
		return nil, kernel.Errf(kernel.CodeValidation, "unknown approval kind %q", kind)
	}
	if strings.TrimSpace(m.Reason) == "" {
		return nil, kernel.Errf(kernel.CodeValidation, "a request needs a reason")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	a := &Approval{ID: kernel.NewID(), ProjectID: projectID, Kind: kind, Status: Pending, Payload: payload,
		Reason: m.Reason, RequiredRole: requiredRole, RequestedBy: m.Actor.UserID, RequestedAt: m.Now, Version: 1}
	a.record(m, EvRequested, map[string]any{"kind": kind, "payload": payload, "required_role": requiredRole})
	return a, nil
}

// Decide records the decision. Eligibility (role, separation of duties) is
// checked by the application layer before calling this.
func (a *Approval) Decide(approve bool, m kernel.Meta) error {
	if a.Status != Pending {
		return kernel.Errf(kernel.CodeInvalidTransition, "approval is already %s", a.Status)
	}
	if !approve && strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a rejection needs a reason")
	}
	at := m.Now
	a.Status = Rejected
	if approve {
		a.Status = Approved
	}
	a.DecidedBy, a.DecidedAt, a.DecisionReason = m.Actor.UserID, &at, m.Reason
	a.Version++
	a.record(m, EvDecided, map[string]any{"decision": a.Status})
	return nil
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
