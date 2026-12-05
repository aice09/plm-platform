// Package organization is the Organization and Department References context.
// Talaan is authoritative; PLM only holds stable references and a cache.
// This package defines the Directory port; adapters implement it.
package organization

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

type Organization struct {
	ID     kernel.ExternalRef `json:"id"`
	Name   string             `json:"name"`
	Active bool               `json:"active"`
}

type Department struct {
	ID     kernel.ExternalRef `json:"id"`
	OrgID  kernel.ExternalRef `json:"organization_id"`
	Name   string             `json:"name"`
	Active bool               `json:"active"`
}

type User struct {
	ID           kernel.ExternalRef `json:"id"`
	Username     string             `json:"username"`
	DisplayName  string             `json:"display_name"`
	OrgID        kernel.ExternalRef `json:"organization_id,omitempty"`
	DepartmentID kernel.ExternalRef `json:"department_id,omitempty"`
	Relationship string             `json:"relationship"` // INTERNAL | EXTERNAL | RESEARCHER
	Active       bool               `json:"active"`
}

// Change is one organizational change observed in the directory feed.
type Change struct {
	Seq        uint64
	Kind       string // organization | department | user
	ID         kernel.ExternalRef
	Op         string // add | modify | delete | move
	OccurredAt time.Time
}

// Sync failure codes stored in directory_sync_runs. Codes only: never the raw error text or a DN.
const (
	SyncUnreachable   = "unreachable"
	SyncTimeout       = "timeout"
	SyncTLSFailed     = "tls_failed"
	SyncBindFailed    = "bind_failed"
	SyncMappingFailed = "mapping_failed"
	// SyncTooManyRemovals: the run would deactivate more users than PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT allows.
	SyncTooManyRemovals = "too_many_removals"
	SyncInternal        = "internal"
)

// SourceError is a failed read of the directory source, classified with a sync code. Err keeps the
// kernel error the API answers with; the sync records Code only.
type SourceError struct {
	Code string
	Err  error
}

func (e *SourceError) Error() string { return e.Err.Error() }
func (e *SourceError) Unwrap() error { return e.Err }

// Directory is the outbound port to the authoritative directory (Talaan).
// Lookups return kernel.CodeNotFound when an ID is unknown and
// kernel.CodeDependency when the directory is unreachable.
type Directory interface {
	User(ctx context.Context, id kernel.ExternalRef) (User, error)
	UserByUsername(ctx context.Context, username string) (User, error)
	Organization(ctx context.Context, id kernel.ExternalRef) (Organization, error)
	Department(ctx context.Context, id kernel.ExternalRef) (Department, error)
	Organizations(ctx context.Context) ([]Organization, error)
	Departments(ctx context.Context, orgID kernel.ExternalRef) ([]Department, error)
	// AllUsers lists every user the directory holds. Only the directory sync calls it (ADR-0021).
	AllUsers(ctx context.Context) ([]User, error)
	// SearchUsers matches name fragments. A non-empty orgID keeps only that organization's users, before the limit.
	SearchUsers(ctx context.Context, query string, orgID kernel.ExternalRef, limit int) ([]User, error)
	// Changes returns directory changes after seq, for event-driven sync and reconciliation.
	Changes(ctx context.Context, after uint64, limit int) ([]Change, uint64, error)
}
