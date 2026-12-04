// Package application holds the Resource Management use cases: requesting
// resources for a project, dispatching requests to RMS, tracking operations and
// reconciling projections (spec section 10, 18.3). Outbound ports are declared
// here; adapters implement them (ADR-0010).
package application

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	"github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// Port is the outbound contract to the Resource Management System. Its written
// specification is docs/architecture/integrations.md, section "RMS port".
type Port interface {
	// Check validates quota and capacity for a request. A refusal is a decision,
	// not an error; an error means RMS could not be asked (kernel.CodeDependency).
	Check(ctx context.Context, r domain.Request) (domain.Decision, error)
	// Submit hands a request to RMS and returns the operation id. RMS treats
	// r.ID as an idempotency key: a repeated submission returns the same
	// operation. A definitive refusal is kernel.CodeValidation; anything else
	// is transient and is retried with the same key.
	Submit(ctx context.Context, r domain.Request) (operationID string, err error)
	// Operation returns the current status of an operation.
	Operation(ctx context.Context, operationID string) (domain.Operation, error)
	// Resources returns the resources RMS currently reports for a project.
	Resources(ctx context.Context, projectID kernel.ID) ([]domain.Resource, error)
}

// Repository is the persistence port. Methods that write run inside the unit of
// work carried by ctx, so requests, projections, journal and outbox commit together.
type Repository interface {
	Create(ctx context.Context, r *domain.Request) error
	// Save writes r if its stored version is expectedVersion.
	Save(ctx context.Context, r *domain.Request, expectedVersion int64) error
	// Get returns the request only when it belongs to projectID.
	Get(ctx context.Context, projectID, id kernel.ID) (*domain.Request, error)
	List(ctx context.Context, projectID kernel.ID) ([]domain.Request, error)
	// DueIDs lists up to limit requests whose next attempt is at or before now. It takes no lock.
	DueIDs(ctx context.Context, now time.Time, limit int) ([]kernel.ID, error)
	// Claim locks one request for update, skipping it if another worker holds it,
	// and returns it only if it is still due at now. It returns nil otherwise.
	Claim(ctx context.Context, id kernel.ID, now time.Time) (*domain.Request, error)
	Resources(ctx context.Context, projectID kernel.ID) ([]domain.Resource, error)
	// UpsertResources writes projections. A resource that another project already
	// owns is not moved; it is returned as a project_conflict finding instead.
	UpsertResources(ctx context.Context, rs []domain.Resource) (conflicts []domain.Drift, err error)
	// ProjectsWithResources lists projects with a succeeded request or a projection.
	ProjectsWithResources(ctx context.Context) ([]kernel.ID, error)
	// RecordDrift is the reconciliation record for one project. It stores its
	// findings, emits one event per new finding and resolves that project's open
	// findings that are gone. Other projects are not touched. Returns new findings.
	RecordDrift(ctx context.Context, projectID kernel.ID, found []domain.Drift, m kernel.Meta) (int, error)
	// OpenDrift records findings without resolving anything (used for conflicts).
	OpenDrift(ctx context.Context, found []domain.Drift, m kernel.Meta) (int, error)
	// ResolveConflict closes the open project_conflict finding of rmsResourceID on projectID and journals the
	// resolution with the reason in m. It is NotFound when that finding is not open.
	ResolveConflict(ctx context.Context, projectID kernel.ID, rmsResourceID string, m kernel.Meta) error
	// MeasureStaleRunning counts requests RUNNING since before cutoff and exports the count.
	MeasureStaleRunning(ctx context.Context, cutoff time.Time) (int, error)
}

// ProjectReader is the narrow view of projects the RMS context needs.
type ProjectReader interface {
	Get(ctx context.Context, id kernel.ID) (*pdomain.Project, error)
}
