// Package kernel is the shared kernel of the PLM bounded contexts: identifiers,
// typed domain errors, actors and the domain event envelope. It has no
// dependency on infrastructure.
package kernel

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ID is an immutable internal identifier (UUIDv7: time-ordered, index friendly).
type ID = uuid.UUID

// NewID returns a new time-ordered identifier.
func NewID() ID { return uuid.Must(uuid.NewV7()) }

// ParseID parses an identifier from its canonical text form.
func ParseID(s string) (ID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return ID{}, Errf(CodeValidation, "invalid id %q", s)
	}
	return id, nil
}

// ExternalRef is a stable identifier owned by another system, such as a Talaan
// entryUUID. It is never a name, DN, username or e-mail address.
type ExternalRef string

// Code is a stable, machine-readable error code exposed by the API.
type Code string

const (
	CodeValidation           Code = "validation_failed"
	CodeNotFound             Code = "not_found"
	CodeConflict             Code = "conflict"
	CodeVersionMismatch      Code = "version_mismatch"
	CodePreconditionRequired Code = "precondition_required"
	CodeForbidden            Code = "forbidden"
	CodeUnauthenticated      Code = "unauthenticated"
	CodeInvalidTransition    Code = "invalid_transition"
	CodeApprovalRequired     Code = "approval_required"
	CodeGovernanceFrozen     Code = "governance_frozen"
	CodeDependency           Code = "dependency_unavailable"
	CodeRateLimited          Code = "rate_limited"
	// CodeRetryLater: the database rolled the request back to break a deadlock or serialization failure. Retry it.
	CodeRetryLater Code = "retry_later"
)

// Error is a domain or application error carrying a stable code.
type Error struct {
	Code    Code
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Errf builds an *Error.
func Errf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf returns the code of err, or "" for an unclassified (internal) error.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Actor is who caused a change, with their organizational context at that time.
// UserID is a Talaan entryUUID; Service is set for service identities.
type Actor struct {
	UserID       ExternalRef `json:"user_id,omitempty"`
	OrgID        ExternalRef `json:"org_id,omitempty"`
	DepartmentID ExternalRef `json:"department_id,omitempty"`
	Service      string      `json:"service,omitempty"`
}

func (a Actor) Valid() bool { return a.UserID != "" || a.Service != "" }

// Event is a material business fact recorded in the append-only journal.
type Event struct {
	ID            ID        `json:"id"`
	AggregateType string    `json:"aggregate_type"`
	AggregateID   ID        `json:"aggregate_id"`
	ProjectID     ID        `json:"project_id"` // the project the fact belongs to (equals AggregateID for projects)
	Type          string    `json:"type"`
	SchemaVersion int       `json:"schema_version"`
	Actor         Actor     `json:"actor"`
	OccurredAt    time.Time `json:"occurred_at"`
	EffectiveAt   time.Time `json:"effective_at"`
	Reason        string    `json:"reason,omitempty"`
	ApprovalRef   string    `json:"approval_ref,omitempty"`
	CorrelationID string    `json:"correlation_id,omitempty"`
	CausationID   string    `json:"causation_id,omitempty"`
	CorrectionOf  *ID       `json:"correction_of,omitempty"` // set on correction/reversal events
	Payload       any       `json:"payload"`                 // JSON-serialisable, domain specific (before/after values)
}

// Meta is the request context every command carries into the domain.
type Meta struct {
	Actor         Actor
	Now           time.Time
	Reason        string
	ApprovalRef   string
	CorrelationID string
	EffectiveAt   time.Time // zero means Now
}

// NewEvent builds an event from command metadata.
func (m Meta) NewEvent(aggType string, aggID, projectID ID, typ string, payload any) Event {
	eff := m.EffectiveAt
	if eff.IsZero() {
		eff = m.Now
	}
	return Event{
		ID: NewID(), AggregateType: aggType, AggregateID: aggID, ProjectID: projectID,
		Type: typ, SchemaVersion: 1, Actor: m.Actor, OccurredAt: m.Now, EffectiveAt: eff,
		Reason: m.Reason, ApprovalRef: m.ApprovalRef, CorrelationID: m.CorrelationID, Payload: payload,
	}
}

// Clock is the time port.
type Clock interface{ Now() time.Time }

// SystemClock is the production clock (UTC, microsecond precision like PostgreSQL).
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
