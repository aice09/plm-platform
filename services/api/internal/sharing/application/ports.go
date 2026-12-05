// Package application holds the Data Sharing use cases (SHR-1): revalidating external grants when a project
// is transferred or a grant expires, and telling the Data Sharing system that a grant ended. Outbound ports are
// declared here; adapters implement them (ADR-0010, ADR-0018).
package application

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mdomain "github.com/aice09/plm-platform/services/api/internal/membership/domain"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Port is the outbound contract to Data Sharing. Its written specification is docs/architecture/integrations.md,
// section "Data Sharing". Revoke must be idempotent on MembershipID: PLM may send the same notice again after a
// failure between the call and the commit (SHR-10).
type Port interface {
	// Revoke tells Data Sharing that the grant has ended, so it stops honouring access under that grant (spec 18.4).
	// Any error leaves the notice owed; PLM retries it. A notice the port accepted and PLM could not clear is sent
	// again with the same MembershipID.
	Revoke(ctx context.Context, r Revocation) error
}

// Alarm is told when the directory-presence circuit breaker stops a revalidation run (SHR-9). The adapter logs it
// at error level and counts it.
type Alarm interface {
	RevocationsHalted(ctx context.Context, projectID kernel.ID, missing, total int)
}

// Revocation is the notice for one ended external grant.
type Revocation struct {
	MembershipID kernel.ID
	ProjectID    kernel.ID
	UserID       kernel.ExternalRef
	RoleKey      string
	Status       string // REMOVED or EXPIRED
	Reason       string
	EndedAt      time.Time
}

// Repository is the persistence view revalidation and notices need. The membership repository implements it.
type Repository interface {
	ActiveMemberships(ctx context.Context, projectID kernel.ID) ([]kernel.ID, error)
	Get(ctx context.Context, id kernel.ID) (*mdomain.Membership, error)
	Save(ctx context.Context, m *mdomain.Membership, expectedVersion int64) error
	NoticeDue(ctx context.Context, limit int) ([]kernel.ID, error)
	// ClaimNotice locks a membership whose notice is owed; nil when it is held elsewhere or already sent.
	ClaimNotice(ctx context.Context, id kernel.ID) (*mdomain.Membership, error)
}

// ProjectReader is the narrow view of projects the revalidation needs.
type ProjectReader interface {
	Get(ctx context.Context, id kernel.ID) (*pdomain.Project, error)
}

// ApprovalReader gives the approval that authorized a grant, which names its requester (the grantor).
type ApprovalReader interface {
	Get(ctx context.Context, id kernel.ID) (*domain.Approval, error)
}
