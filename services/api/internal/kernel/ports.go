package kernel

import "context"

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
