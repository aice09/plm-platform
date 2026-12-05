package application

import (
	"context"
	"errors"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// ErrAlreadyRunning means another sync holds the lock. The run is skipped and nothing is recorded.
var ErrAlreadyRunning = errors.New("already running")

// Statuses of a directory_sync_runs row.
const (
	StatusRequested = "REQUESTED"
	StatusRunning   = "RUNNING"
	StatusSucceeded = "SUCCEEDED"
	StatusFailed    = "FAILED"
)

// Snapshot is everything one sync read from the source. Users carry their organization, taken from the
// snapshot's departments.
type Snapshot struct {
	Orgs  []organization.Organization
	Depts []organization.Department
	Users []organization.User
}

// Counts are the rows one successful run added, updated and deactivated, over all three tables.
type Counts struct{ Added, Updated, Deactivated int }

// RunResult is the outcome of one run that reached the run record.
type RunResult struct {
	ID        kernel.ID
	Status    string
	ErrorCode string
	Counts    Counts
}

// SyncRun is one row of directory_sync_runs, as the sync-runs endpoint shows it. Codes only.
type SyncRun struct {
	ID          kernel.ID  `json:"id"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Status      string     `json:"status"`
	ErrorCode   string     `json:"error_code,omitempty"`
	Added       int        `json:"added"`
	Updated     int        `json:"updated"`
	Deactivated int        `json:"deactivated"`
}

// SyncStore is the port to directory_sync_runs and the directory tables.
type SyncStore interface {
	// TryLock takes the sync lock without waiting. release frees it.
	TryLock(ctx context.Context) (release func(), ok bool, err error)
	// Pending reports whether an administrator asked for a run, and when the last run started.
	Pending(ctx context.Context) (requested bool, lastStarted time.Time, err error)
	// Begin records the start of a run: it claims a REQUESTED row, or inserts one. It first fails any RUNNING row
	// left by a worker that stopped, which is safe because the lock is held.
	Begin(ctx context.Context, started time.Time) (kernel.ID, error)
	// Apply writes the snapshot, deactivates rows it did not see and marks the run SUCCEEDED, in one transaction.
	// It fails with a too_many_removals SourceError when it would deactivate more than maxRemovedPercent of the
	// active users (and more than RemovalFloor of them), or every active user while maxRemovedPercent is below 100,
	// and then changes nothing.
	Apply(ctx context.Context, id kernel.ID, started, finished time.Time, snap Snapshot, maxRemovedPercent int) (Counts, error)
	// Fail marks the run FAILED with a code.
	Fail(ctx context.Context, id kernel.ID, finished time.Time, code string) error
	// Request inserts a REQUESTED run, or returns the one already requested.
	Request(ctx context.Context, now time.Time) (kernel.ID, error)
	// Runs returns the latest runs, newest first.
	Runs(ctx context.Context, limit int) ([]SyncRun, error)
	// LastSucceeded returns when the last successful run finished, or the zero time.
	LastSucceeded(ctx context.Context) (time.Time, error)
}

// SyncSource is what a run reads from a directory source: the organizations, their departments and every user.
type SyncSource interface {
	Organizations(ctx context.Context) ([]organization.Organization, error)
	Departments(ctx context.Context, orgID kernel.ExternalRef) ([]organization.Department, error)
	AllUsers(ctx context.Context) ([]organization.User, error)
}

// SourceProvider picks the source for one run. It returns ErrLocalMode when PLM manages the directory itself.
type SourceProvider interface {
	Select(ctx context.Context) (SyncSource, error)
}

// ErrLocalMode means the directory source is PLM-managed (ADR-0021): no run is started and nothing is recorded.
var ErrLocalMode = errors.New("the directory source is managed in PLM: nothing to sync")

// SyncService copies the directory source into PLM's tables (ADR-0021). Only the worker runs it.
type SyncService struct {
	Store SyncStore
	// Source is the deploy-time directory adapter (PLM_TALAAN_*). It is read when no source is stored, and it
	// is the source when Sources is nil. The sync never reads through the cutover gate.
	Source SyncSource
	// Sources chooses the source per run from the stored directory source (ADR-0021).
	Sources SourceProvider
	Clock   kernel.Clock
	// MaxRemovedPercent bounds the share of active users one run may deactivate (PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT).
	// 0 means DefaultMaxRemovedPercent. A partial read of the source must not remove access in bulk.
	MaxRemovedPercent int
}

// DefaultMaxRemovedPercent and RemovalFloor shape the bulk-removal guard: a run may always deactivate up to
// RemovalFloor users, and beyond that at most the percentage of the active users; never all of them below 100.
const (
	DefaultMaxRemovedPercent = 50
	RemovalFloor             = 5
)

// RunsLimit is how many runs the sync-runs endpoint returns.
const RunsLimit = 20

// Request asks the worker for a run now. Administrators only. Returns the run id.
func (s *SyncService) Request(ctx context.Context, sub identity.Subject) (kernel.ID, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return kernel.ID{}, err
	}
	// In local mode no run would ever serve the request, so it is refused instead of left waiting.
	if lm, ok := s.Sources.(interface {
		LocalMode(context.Context) (bool, error)
	}); ok {
		local, err := lm.LocalMode(ctx)
		if err != nil {
			return kernel.ID{}, err
		}
		if local {
			return kernel.ID{}, kernel.Errf(kernel.CodeConflict, "the directory is managed in PLM (local mode): there is nothing to sync")
		}
	}
	return s.Store.Request(ctx, s.Clock.Now())
}

// Runs returns the latest sync runs. Administrators and auditors only.
func (s *SyncService) Runs(ctx context.Context, sub identity.Subject) ([]SyncRun, error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return nil, err
	}
	return s.Store.Runs(ctx, RunsLimit)
}

// LastSucceeded returns when the last successful sync finished, or the zero time.
func (s *SyncService) LastSucceeded(ctx context.Context) (time.Time, error) {
	return s.Store.LastSucceeded(ctx)
}

// RunDue is the worker's entry point. It runs a sync when one was requested or the interval has passed since the
// last start, and returns nil when neither holds or another run holds the lock.
func (s *SyncService) RunDue(ctx context.Context, interval time.Duration) (*RunResult, error) {
	requested, last, err := s.Store.Pending(ctx)
	if err != nil {
		return nil, err
	}
	if !requested && s.Clock.Now().Sub(last) < interval {
		return nil, nil
	}
	r, err := s.Run(ctx)
	if errors.Is(err, ErrAlreadyRunning) || errors.Is(err, ErrLocalMode) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Run reads the source and copies it into the tables. A failed read or mapping is recorded as a FAILED run with
// its code and returned as a result, not as an error. ErrAlreadyRunning means the lock was taken; ErrLocalMode
// means the source is PLM-managed, and then nothing is locked or recorded.
func (s *SyncService) Run(ctx context.Context) (RunResult, error) {
	src, srcErr := s.source(ctx)
	if errors.Is(srcErr, ErrLocalMode) {
		return RunResult{}, ErrLocalMode
	}
	release, ok, err := s.Store.TryLock(ctx)
	if err != nil {
		return RunResult{}, err
	}
	if !ok {
		return RunResult{}, ErrAlreadyRunning
	}
	defer release()
	started := s.Clock.Now()
	id, err := s.Store.Begin(ctx, started)
	if err != nil {
		return RunResult{}, err
	}
	err = srcErr
	if err == nil {
		var snap Snapshot
		if snap, err = s.read(ctx, src); err == nil {
			var counts Counts
			limit := s.MaxRemovedPercent
			if limit == 0 {
				limit = DefaultMaxRemovedPercent
			}
			counts, err = s.Store.Apply(ctx, id, started, s.Clock.Now(), snap, limit)
			if err == nil {
				return RunResult{ID: id, Status: StatusSucceeded, Counts: counts}, nil
			}
		}
	}
	code := syncCode(err)
	// The failure is recorded even when ctx ended the run, so the run does not stay RUNNING.
	if err := s.Store.Fail(context.WithoutCancel(ctx), id, s.Clock.Now(), code); err != nil {
		return RunResult{}, err
	}
	return RunResult{ID: id, Status: StatusFailed, ErrorCode: code}, nil
}

// syncCode maps a failure to a stored code. Only codes are kept; the error text is dropped.
func syncCode(err error) string {
	var se *organization.SourceError
	if errors.As(err, &se) {
		return se.Code
	}
	switch kernel.CodeOf(err) {
	case kernel.CodeDependency:
		return organization.SyncUnreachable
	case kernel.CodeValidation, kernel.CodeConflict:
		return organization.SyncMappingFailed
	}
	return organization.SyncInternal
}

// source returns the source for this run: the stored one, or the deploy-time adapter when none is stored.
func (s *SyncService) source(ctx context.Context) (SyncSource, error) {
	if s.Sources == nil {
		return s.Source, nil
	}
	return s.Sources.Select(ctx)
}

// read takes the whole snapshot from the source, and checks that it can be stored.
func (s *SyncService) read(ctx context.Context, src SyncSource) (Snapshot, error) {
	var snap Snapshot
	var err error
	if snap.Orgs, err = src.Organizations(ctx); err != nil {
		return Snapshot{}, err
	}
	for _, o := range snap.Orgs {
		depts, err := src.Departments(ctx, o.ID)
		if err != nil {
			return Snapshot{}, err
		}
		snap.Depts = append(snap.Depts, depts...)
	}
	if snap.Users, err = src.AllUsers(ctx); err != nil {
		return Snapshot{}, err
	}
	if err := checkSnapshot(&snap); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

// checkSnapshot refuses data the tables cannot hold: empty or repeated IDs and empty or repeated usernames. Each is
// a mapping failure. It also sets every user's organization from the snapshot's departments.
func checkSnapshot(snap *Snapshot) error {
	// An empty answer is what a wrong base DN gives (a 404 reads as no entries). Copying it would deactivate every
	// row, so it is refused rather than stored.
	if len(snap.Orgs) == 0 || len(snap.Depts) == 0 || len(snap.Users) == 0 {
		return kernel.Errf(kernel.CodeValidation, "the directory source returned no organizations, departments or users")
	}
	orgOf := map[kernel.ExternalRef]kernel.ExternalRef{}
	orgIDs := map[kernel.ExternalRef]bool{}
	for _, o := range snap.Orgs {
		if o.ID == "" || orgIDs[o.ID] {
			return kernel.Errf(kernel.CodeValidation, "organization ids must be unique and not empty")
		}
		orgIDs[o.ID] = true
	}
	deptIDs := map[kernel.ExternalRef]bool{}
	for _, d := range snap.Depts {
		if d.ID == "" || deptIDs[d.ID] {
			return kernel.Errf(kernel.CodeValidation, "department ids must be unique and not empty")
		}
		deptIDs[d.ID] = true
		orgOf[d.ID] = d.OrgID
	}
	names := map[string]bool{}
	userIDs := map[kernel.ExternalRef]bool{}
	for i := range snap.Users {
		u := &snap.Users[i]
		if u.ID == "" || u.Username == "" || userIDs[u.ID] || names[u.Username] {
			return kernel.Errf(kernel.CodeValidation, "user ids and usernames must be unique and not empty")
		}
		userIDs[u.ID], names[u.Username] = true, true
		// A department the source no longer lists (dissolved, ORG-2) leaves the user without an organization;
		// it does not fail the run, which would stop every other change from being copied.
		u.OrgID = orgOf[u.DepartmentID]
	}
	return nil
}
