package kernel

import (
	"context"
	"time"
)

// UnitOfWork runs fn atomically: every repository call made with the ctx passed
// to fn joins one database transaction, including event and outbox writes.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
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
