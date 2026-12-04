// Package domain is the Project Membership and Roles bounded context.
// A membership is its own aggregate (not part of Project) so that adding a
// member never locks or loads the whole project graph.
package domain

import (
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "membership"

const (
	EvMemberAdded   = "member_added"
	EvMemberRemoved = "member_removed"
	EvMemberExpired = "member_expired"
)

// Role is a configurable project role from the role catalog.
type Role struct {
	Key             string   `json:"key"`
	Name            string   `json:"name"`
	Permissions     []string `json:"permissions"`
	ExternalAllowed bool     `json:"external_allowed"` // may be held by external users/researchers
	System          bool     `json:"system"`           // seeded default, cannot be deleted
}

type Status string

const (
	StatusActive  Status = "ACTIVE"
	StatusRemoved Status = "REMOVED"
	StatusExpired Status = "EXPIRED"
)

// Membership is one person holding one project role for an effective period.
type Membership struct {
	ID            kernel.ID          `json:"id"`
	ProjectID     kernel.ID          `json:"project_id"`
	UserID        kernel.ExternalRef `json:"user_id"`
	RoleKey       string             `json:"role"`
	Relationship  string             `json:"relationship"`
	Status        Status             `json:"status"`
	ValidFrom     time.Time          `json:"valid_from"`
	ValidUntil    *time.Time         `json:"valid_until,omitempty"`
	AddedBy       kernel.ExternalRef `json:"added_by"`
	SponsorID     kernel.ExternalRef `json:"sponsor_id,omitempty"` // internal sponsor of an external collaborator
	Justification string             `json:"justification,omitempty"`
	ApprovalRef   string             `json:"approval_ref,omitempty"`
	RemovedAt     *time.Time         `json:"removed_at,omitempty"`
	RemovedBy     kernel.ExternalRef `json:"removed_by,omitempty"`
	RemovalReason string             `json:"removal_reason,omitempty"`
	Version       int64              `json:"version"`
	CreatedAt     time.Time          `json:"created_at"`

	pending []kernel.Event
}

func (m *Membership) PendingEvents() []kernel.Event { return m.pending }
func (m *Membership) ClearEvents()                  { m.pending = nil }

// AddInput describes a new membership.
type AddInput struct {
	ProjectID     kernel.ID
	UserID        kernel.ExternalRef
	Relationship  string // from the directory: INTERNAL | EXTERNAL | RESEARCHER
	UserActive    bool
	Role          Role
	ValidFrom     time.Time // zero = now
	ValidUntil    *time.Time
	SponsorID     kernel.ExternalRef
	Justification string
}

// MaxExternalTerm bounds external access; longer access needs a renewal.
const MaxExternalTerm = 366 * 24 * time.Hour

// Add validates and creates a membership (spec §4.4, §7.1).
func Add(in AddInput, m kernel.Meta) (*Membership, error) {
	if in.ValidFrom.IsZero() {
		in.ValidFrom = m.Now
	}
	external := in.Relationship != "INTERNAL"
	switch {
	case in.UserID == "":
		return nil, kernel.Errf(kernel.CodeValidation, "user is required")
	case !in.UserActive:
		return nil, kernel.Errf(kernel.CodeValidation, "user is not active in the directory")
	case in.Role.Key == "":
		return nil, kernel.Errf(kernel.CodeValidation, "role is required")
	case in.ValidUntil != nil && !in.ValidUntil.After(in.ValidFrom):
		return nil, kernel.Errf(kernel.CodeValidation, "valid_until must be after valid_from")
	case external && !in.Role.ExternalAllowed:
		return nil, kernel.Errf(kernel.CodeValidation, "role %q cannot be held by an external user", in.Role.Key)
	}
	if external {
		switch {
		case in.SponsorID == "" || in.SponsorID == in.UserID:
			return nil, kernel.Errf(kernel.CodeValidation, "external access needs a named internal sponsor")
		case strings.TrimSpace(in.Justification) == "":
			return nil, kernel.Errf(kernel.CodeValidation, "external access needs a business justification")
		case in.ValidUntil == nil:
			return nil, kernel.Errf(kernel.CodeValidation, "external access needs an expiry date")
		case in.ValidUntil.Sub(in.ValidFrom) > MaxExternalTerm:
			return nil, kernel.Errf(kernel.CodeValidation, "external access may last at most 366 days")
		case strings.TrimSpace(m.ApprovalRef) == "":
			return nil, kernel.Errf(kernel.CodeApprovalRequired, "external access requires an approval")
		}
	}
	ms := &Membership{
		ID: kernel.NewID(), ProjectID: in.ProjectID, UserID: in.UserID, RoleKey: in.Role.Key,
		Relationship: in.Relationship, Status: StatusActive, ValidFrom: in.ValidFrom, ValidUntil: in.ValidUntil,
		AddedBy: m.Actor.UserID, SponsorID: in.SponsorID, Justification: in.Justification,
		ApprovalRef: m.ApprovalRef, Version: 1, CreatedAt: m.Now,
	}
	ms.record(m, EvMemberAdded, map[string]any{"after": ms.snapshot()})
	return ms, nil
}

func (ms *Membership) snapshot() map[string]any {
	return map[string]any{"membership_id": ms.ID, "user_id": ms.UserID, "role": ms.RoleKey,
		"relationship": ms.Relationship, "valid_from": ms.ValidFrom, "valid_until": ms.ValidUntil,
		"sponsor_id": ms.SponsorID, "status": ms.Status}
}

func (ms *Membership) record(m kernel.Meta, typ string, payload any) {
	ms.pending = append(ms.pending, m.NewEvent(AggregateType, ms.ID, ms.ProjectID, typ, payload))
}

// EffectiveAt reports whether the membership grants its role at instant t.
func (ms *Membership) EffectiveAt(t time.Time) bool {
	if t.Before(ms.ValidFrom) {
		return false
	}
	if ms.ValidUntil != nil && !t.Before(*ms.ValidUntil) {
		return false
	}
	return ms.RemovedAt == nil || t.Before(*ms.RemovedAt)
}

// Remove ends the membership now. History is kept; the row is never deleted.
func (ms *Membership) Remove(m kernel.Meta) error {
	if ms.Status != StatusActive {
		return kernel.Errf(kernel.CodeInvalidTransition, "membership is already %s", ms.Status)
	}
	if strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a removal reason is required")
	}
	at := m.Now
	ms.Status, ms.RemovedAt, ms.RemovedBy, ms.RemovalReason = StatusRemoved, &at, m.Actor.UserID, m.Reason
	ms.Version++
	ms.record(m, EvMemberRemoved, map[string]any{"before": "ACTIVE", "after": ms.snapshot(), "reason": m.Reason})
	return nil
}

// Expire marks a membership whose validity ended. Downstream systems (Data
// Sharing, RMS) enforce revocation on the emitted event.
func (ms *Membership) Expire(m kernel.Meta) error {
	if ms.Status != StatusActive || ms.ValidUntil == nil || m.Now.Before(*ms.ValidUntil) {
		return kernel.Errf(kernel.CodeInvalidTransition, "membership is not due to expire")
	}
	ms.Status = StatusExpired
	ms.Version++
	ms.record(m, EvMemberExpired, map[string]any{"after": ms.snapshot()})
	return nil
}
