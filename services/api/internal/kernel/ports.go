package kernel

import (
	"context"
	"errors"
	"time"
)

// UnitOfWork runs fn atomically: every repository call made with the ctx passed
// to fn joins one database transaction, including event and outbox writes.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// CommitErr wraps a refusal that must be kept: the outermost unit of work commits what fn wrote
// (for example a journaled refusal) and then returns the wrapped error, instead of rolling back.
type CommitErr struct{ Err error }

func (e *CommitErr) Error() string { return e.Err.Error() }
func (e *CommitErr) Unwrap() error { return e.Err }

// Committed reports whether err is a CommitErr, and returns the error it wraps.
func Committed(err error) (error, bool) {
	var ce *CommitErr
	if errors.As(err, &ce) {
		return ce.Err, true
	}
	return err, false
}

// Page is a keyset-paginated result.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type corrKey struct{}

// WithCorrelationID stores the request correlation id carried into events.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, corrKey{}, id)
}

func CorrelationID(ctx context.Context) string { v, _ := ctx.Value(corrKey{}).(string); return v }

// AuditEntry records an administrative change to governance configuration
// (policies, roles, classifications, project types). It is not a project event.
type AuditEntry struct {
	OccurredAt    time.Time
	Actor         Actor
	Action        string
	Target        string
	Reason        string
	Before, After any
	CorrelationID string
}

// Auditor appends audit entries in the caller's unit of work.
type Auditor interface {
	Audit(ctx context.Context, e AuditEntry) error
}
