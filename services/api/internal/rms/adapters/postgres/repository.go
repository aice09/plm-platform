// Package postgres implements the Resource Management repository.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/rms/application"
	"github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

var (
	driftTotal = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_rms_drift_total",
		Help: "RMS reconciliation findings that are new (one per divergence, not per pass)."})
	staleRunning = prometheus.NewGauge(prometheus.GaugeOpts{Name: "plm_rms_requests_running_stale",
		Help: "RMS requests RUNNING for longer than the stale threshold (24 h). Polling never gives up on its own."})
)

func init() { prometheus.MustRegister(driftTotal, staleRunning) }

type Repository struct{ DB *database.DB }

var _ application.Repository = (*Repository)(nil)

const cols = `id, project_id, resource_type, quantity, region, purpose, requested_by, status, rms_operation_id,
	failure_reason, attempts, last_error, next_attempt_at, accepted_at, version, created_at, updated_at`

func scanRequest(row interface{ Scan(...any) error }) (domain.Request, error) {
	var r domain.Request
	err := row.Scan(&r.ID, &r.ProjectID, &r.ResourceType, &r.Quantity, &r.Region, &r.Purpose, &r.RequestedBy, &r.Status,
		&r.OperationID, &r.FailureReason, &r.Attempts, &r.LastError, &r.NextAttemptAt, &r.AcceptedAt, &r.Version,
		&r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (r *Repository) Create(ctx context.Context, req *domain.Request) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO rms_resource_requests (`+cols+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
			req.ID, req.ProjectID, req.ResourceType, req.Quantity, req.Region, req.Purpose, req.RequestedBy, req.Status,
			req.OperationID, req.FailureReason, req.Attempts, req.LastError, req.NextAttemptAt, req.AcceptedAt,
			req.Version, req.CreatedAt, req.UpdatedAt); err != nil {
			return database.MapError(err, "resource request")
		}
		err := r.DB.Append(ctx, req.PendingEvents(), nil)
		req.ClearEvents()
		return err
	})
}

func (r *Repository) Save(ctx context.Context, req *domain.Request, expectedVersion int64) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		tag, err := r.DB.Q(ctx).Exec(ctx, `UPDATE rms_resource_requests SET status=$3, rms_operation_id=$4,
			failure_reason=$5, attempts=$6, last_error=$7, next_attempt_at=$8, accepted_at=$9, version=$10, updated_at=$11
			WHERE id=$1 AND version=$2`, req.ID, expectedVersion, req.Status, req.OperationID, req.FailureReason,
			req.Attempts, req.LastError, req.NextAttemptAt, req.AcceptedAt, req.Version, req.UpdatedAt)
		if err != nil {
			return database.MapError(err, "resource request")
		}
		if tag.RowsAffected() != 1 {
			return kernel.Errf(kernel.CodeVersionMismatch, "resource request changed concurrently")
		}
		err = r.DB.Append(ctx, req.PendingEvents(), nil)
		req.ClearEvents()
		return err
	})
}

func (r *Repository) Get(ctx context.Context, projectID, id kernel.ID) (*domain.Request, error) {
	req, err := scanRequest(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM rms_resource_requests
		WHERE project_id=$1 AND id=$2`, projectID, id))
	if err != nil {
		return nil, database.MapError(err, "resource request")
	}
	return &req, nil
}

func (r *Repository) List(ctx context.Context, projectID kernel.ID) ([]domain.Request, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM rms_resource_requests WHERE project_id=$1
		ORDER BY created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Request{}
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (r *Repository) DueIDs(ctx context.Context, now time.Time, limit int) ([]kernel.ID, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT id FROM rms_resource_requests
		WHERE status IN ('PENDING','RUNNING') AND next_attempt_at <= $1
		ORDER BY next_attempt_at, id LIMIT $2`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kernel.ID
	for rows.Next() {
		var id kernel.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Claim locks the row with SKIP LOCKED, so a request another worker is advancing
// is skipped rather than waited for. It returns nil when the row is not due.
func (r *Repository) Claim(ctx context.Context, id kernel.ID, now time.Time) (*domain.Request, error) {
	req, err := scanRequest(r.DB.Q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM rms_resource_requests
		WHERE id=$1 AND status IN ('PENDING','RUNNING') AND next_attempt_at <= $2
		FOR UPDATE SKIP LOCKED`, id, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *Repository) Resources(ctx context.Context, projectID kernel.ID) ([]domain.Resource, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT rms_resource_id, project_id, request_id, resource_type, quantity,
		region, status, synced_at FROM rms_resources WHERE project_id=$1 ORDER BY rms_resource_id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Resource{}
	for rows.Next() {
		var x domain.Resource
		if err := rows.Scan(&x.RMSResourceID, &x.ProjectID, &x.RequestID, &x.ResourceType, &x.Quantity, &x.Region,
			&x.Status, &x.SyncedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// UpsertResources never moves a projection to another project: a row owned by a
// different project is returned as a conflict for the caller to record.
func (r *Repository) UpsertResources(ctx context.Context, rs []domain.Resource) ([]domain.Drift, error) {
	var conflicts []domain.Drift
	for _, x := range rs {
		var owner kernel.ID
		err := r.DB.Q(ctx).QueryRow(ctx, `SELECT project_id FROM rms_resources WHERE rms_resource_id=$1`,
			x.RMSResourceID).Scan(&owner)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return nil, err
		case owner != x.ProjectID:
			conflicts = append(conflicts, domain.Drift{Kind: domain.DriftProjectConflict,
				RMSResourceID: x.RMSResourceID, ProjectID: x.ProjectID})
			continue
		}
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO rms_resources (rms_resource_id, project_id, request_id,
			resource_type, quantity, region, status, synced_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (rms_resource_id) DO UPDATE SET
			request_id=COALESCE(EXCLUDED.request_id, rms_resources.request_id), resource_type=EXCLUDED.resource_type,
			quantity=EXCLUDED.quantity, region=EXCLUDED.region, status=EXCLUDED.status, synced_at=EXCLUDED.synced_at`,
			x.RMSResourceID, x.ProjectID, x.RequestID, x.ResourceType, x.Quantity, x.Region, x.Status, x.SyncedAt); err != nil {
			return nil, database.MapError(err, "resource projection")
		}
	}
	return conflicts, nil
}

func (r *Repository) ProjectsWithResources(ctx context.Context) ([]kernel.ID, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT project_id FROM rms_resource_requests WHERE status='SUCCEEDED'
		UNION SELECT project_id FROM rms_resources ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kernel.ID
	for rows.Next() {
		var id kernel.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RecordDrift follows the directory reconciliation pattern for one project:
// its open findings not seen in this pass are resolved. project_conflict findings are never
// resolved here: only a person closes them. Other projects are not touched.
func (r *Repository) RecordDrift(ctx context.Context, projectID kernel.ID, found []domain.Drift, m kernel.Meta) (int, error) {
	n := 0
	err := r.DB.Do(ctx, func(ctx context.Context) error {
		q := r.DB.Q(ctx)
		if _, err := q.Exec(ctx, `UPDATE rms_drift SET seen=false WHERE resolved_at IS NULL AND project_id=$1
			AND kind <> 'project_conflict'`, projectID); err != nil {
			return err
		}
		k, err := r.openDrift(ctx, found, m)
		n = k
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, `UPDATE rms_drift SET resolved_at=$2 WHERE resolved_at IS NULL AND NOT seen AND project_id=$1
			AND kind <> 'project_conflict'`,
			projectID, m.Now)
		return err
	})
	if err == nil {
		driftTotal.Add(float64(n))
	}
	return n, err
}

// OpenDrift records findings without resolving any earlier ones.
func (r *Repository) OpenDrift(ctx context.Context, found []domain.Drift, m kernel.Meta) (int, error) {
	n := 0
	err := r.DB.Do(ctx, func(ctx context.Context) error {
		k, err := r.openDrift(ctx, found, m)
		n = k
		return err
	})
	if err == nil {
		driftTotal.Add(float64(n))
	}
	return n, err
}

// ResolveConflict closes the one open project_conflict finding and journals it. Reconciliation never does this.
func (r *Repository) ResolveConflict(ctx context.Context, projectID kernel.ID, rmsResourceID string, m kernel.Meta) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		tag, err := r.DB.Q(ctx).Exec(ctx, `UPDATE rms_drift SET resolved_at=$4 WHERE kind=$1 AND project_id=$2
			AND rms_resource_id=$3 AND resolved_at IS NULL`, domain.DriftProjectConflict, projectID, rmsResourceID, m.Now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return kernel.Errf(kernel.CodeNotFound, "no open project conflict for this resource")
		}
		ev := m.NewEvent("resource_projection", projectID, projectID, domain.EvDriftResolved,
			map[string]any{"kind": domain.DriftProjectConflict, "rms_resource_id": rmsResourceID})
		return r.DB.Append(ctx, []kernel.Event{ev}, nil)
	})
}

// openDrift stores each finding once while it is open and emits one journal event per new one.
func (r *Repository) openDrift(ctx context.Context, found []domain.Drift, m kernel.Meta) (int, error) {
	q := r.DB.Q(ctx)
	n := 0
	for _, d := range found {
		var isNew bool // xmax = 0 only for a freshly inserted row
		if err := q.QueryRow(ctx, `INSERT INTO rms_drift (kind, rms_resource_id, project_id, detected_at, seen)
			VALUES ($1,$2,$3,$4,true) ON CONFLICT (kind, rms_resource_id, project_id) WHERE resolved_at IS NULL
			DO UPDATE SET seen=true RETURNING (xmax = 0)`, d.Kind, d.RMSResourceID, d.ProjectID, m.Now).Scan(&isNew); err != nil {
			return n, database.MapError(err, "resource drift")
		}
		if !isNew {
			continue
		}
		ev := m.NewEvent("resource_projection", d.ProjectID, d.ProjectID, domain.EvDriftDetected,
			map[string]any{"kind": d.Kind, "rms_resource_id": d.RMSResourceID, "action": "review against RMS"})
		if err := r.DB.Append(ctx, []kernel.Event{ev}, nil); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (r *Repository) MeasureStaleRunning(ctx context.Context, cutoff time.Time) (int, error) {
	var n int
	if err := r.DB.Q(ctx).QueryRow(ctx, `SELECT count(*) FROM rms_resource_requests
		WHERE status='RUNNING' AND accepted_at < $1`, cutoff).Scan(&n); err != nil {
		return 0, err
	}
	staleRunning.Set(float64(n))
	return n, nil
}
