// Package domain is the Department Participation bounded context (spec §8):
// a department takes part in a project for a purpose and an effective period.
// Participation never changes ownership; the primary department lives on the
// project. A participation is its own aggregate, so joining does not load the
// whole project graph.
package domain

import (
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "participation"

// Event types (published as plm.project.<type>.v1).
const (
	EvJoined = "department_joined"
	EvLeft   = "department_left"
)

const maxPurpose = 500

// Participation is one department participating in one project for a period.
// The row is never deleted: leaving closes the period and keeps the history.
type Participation struct {
	ID             kernel.ID          `json:"id"`
	ProjectID      kernel.ID          `json:"project_id"`
	DepartmentID   kernel.ExternalRef `json:"department_id"`
	OrganizationID kernel.ExternalRef `json:"organization_id"`
	Purpose        string             `json:"purpose"`
	ValidFrom      time.Time          `json:"valid_from"`
	ValidUntil     *time.Time         `json:"valid_until,omitempty"`
	ApprovalRef    string             `json:"approval_ref,omitempty"`
	AddedBy        kernel.ExternalRef `json:"added_by"`
	EndedBy        kernel.ExternalRef `json:"ended_by,omitempty"`
	EndReason      string             `json:"end_reason,omitempty"`
	Version        int64              `json:"version"`
	CreatedAt      time.Time          `json:"created_at"`

	pending []kernel.Event
}

func (p *Participation) PendingEvents() []kernel.Event { return p.pending }
func (p *Participation) ClearEvents()                  { p.pending = nil }

// JoinInput holds the request and the project and department facts the rules need.
type JoinInput struct {
	ProjectID      kernel.ID
	PrimaryDeptID  kernel.ExternalRef // current primary department of the project
	OwnerOrgID     kernel.ExternalRef // organization that owns the project
	DepartmentID   kernel.ExternalRef
	OrganizationID kernel.ExternalRef // organization the department belongs to
	Purpose        string
	ValidFrom      time.Time // zero = now
	ValidUntil     *time.Time
}

// CrossOrg reports whether the department belongs to another organization.
func (in JoinInput) CrossOrg() bool { return in.OrganizationID != in.OwnerOrgID }

// Join validates and creates a participation. A cross-organization participation
// needs an approval reference (spec §8, §5.2); callers probe with a placeholder
// reference to validate before they open the approval.
func Join(in JoinInput, m kernel.Meta) (*Participation, error) {
	if in.ValidFrom.IsZero() {
		in.ValidFrom = m.Now
	}
	purpose := strings.TrimSpace(in.Purpose)
	switch {
	case in.DepartmentID == "" || in.OrganizationID == "":
		return nil, kernel.Errf(kernel.CodeValidation, "department and its organization are required")
	case purpose == "" || len(purpose) > maxPurpose:
		return nil, kernel.Errf(kernel.CodeValidation, "a purpose is required (max %d characters)", maxPurpose)
	case in.DepartmentID == in.PrimaryDeptID:
		return nil, kernel.Errf(kernel.CodeValidation, "the primary department cannot also participate")
	case in.ValidFrom.Before(m.Now):
		return nil, kernel.Errf(kernel.CodeValidation, "participation cannot start in the past")
	case in.ValidUntil != nil && !in.ValidUntil.After(in.ValidFrom):
		return nil, kernel.Errf(kernel.CodeValidation, "valid_until must be after valid_from")
	case in.CrossOrg() && strings.TrimSpace(m.ApprovalRef) == "":
		return nil, kernel.Errf(kernel.CodeApprovalRequired, "cross-organization participation requires an approval")
	}
	p := &Participation{
		ID: kernel.NewID(), ProjectID: in.ProjectID, DepartmentID: in.DepartmentID, OrganizationID: in.OrganizationID,
		Purpose: purpose, ValidFrom: in.ValidFrom, ValidUntil: in.ValidUntil, ApprovalRef: m.ApprovalRef,
		AddedBy: m.Actor.UserID, Version: 1, CreatedAt: m.Now,
	}
	p.record(m, EvJoined, map[string]any{"after": p.snapshot(), "cross_org": in.CrossOrg()})
	return p, nil
}

// Leave ends the participation at m.Now with a reason. Nothing else changes:
// work products, resource access and project ownership are not touched.
func (p *Participation) Leave(m kernel.Meta) error {
	switch {
	case p.EndedBy != "" || (p.ValidUntil != nil && !p.ValidUntil.After(m.Now)):
		return kernel.Errf(kernel.CodeInvalidTransition, "the department has already left this project")
	case strings.TrimSpace(m.Reason) == "":
		return kernel.Errf(kernel.CodeValidation, "a reason is required to leave")
	case !m.Now.After(p.ValidFrom):
		// The stored period needs valid_until > valid_from; a participation cannot end before it has started.
		return kernel.Errf(kernel.CodeInvalidTransition, "the participation has not started yet; it can only end after %s", p.ValidFrom.Format(time.RFC3339))
	}
	before := p.snapshot()
	at := m.Now
	p.ValidUntil, p.EndedBy, p.EndReason = &at, m.Actor.UserID, m.Reason
	p.Version++
	p.record(m, EvLeft, map[string]any{"before": before, "after": p.snapshot(), "reason": m.Reason})
	return nil
}

func (p *Participation) snapshot() map[string]any {
	return map[string]any{"participation_id": p.ID, "department_id": p.DepartmentID,
		"organization_id": p.OrganizationID, "purpose": p.Purpose, "valid_from": p.ValidFrom,
		"valid_until": p.ValidUntil, "approval_ref": p.ApprovalRef}
}

func (p *Participation) record(m kernel.Meta, typ string, payload any) {
	p.pending = append(p.pending, m.NewEvent(AggregateType, p.ID, p.ProjectID, typ, payload))
}
