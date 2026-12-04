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
	Email        string             `json:"email,omitempty"`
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
	SearchUsers(ctx context.Context, query string, limit int) ([]User, error)
	// Changes returns directory changes after seq, for event-driven sync and reconciliation.
	Changes(ctx context.Context, after uint64, limit int) ([]Change, uint64, error)
}
