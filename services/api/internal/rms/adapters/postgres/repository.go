// Package postgres implements the Resource Management repository.
package postgres

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/rms/application"
	"github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

var driftTotal = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_rms_drift_total",
	Help: "RMS reconciliation findings that are new (one per divergence, not per pass)."})

func init() { prometheus.MustRegister(driftTotal) }

type Repository struct{ DB *database.DB }

var _ application.Repository = (*Repository)(nil)

const cols = `id, project_id, resource_type, quantity, region, purpose, requested_by, status, rms_operation_id,
	failure_reason, attempts, last_error, next_attempt_at, version, created_at, updated_at`

func scanRequest(row interface{ Scan(...any) error }) (domain.Request, error) {
	var r domain.Request
	err := row.Scan(&r.ID, &r.ProjectID, &r.ResourceType, &r.Quantity, &r.Region, &r.Purpose, &r.RequestedBy, &r.Status,
		&r.OperationID, &r.FailureReason, &r.Attempts, &r.LastError, &r.NextAttemptAt, &r.Version, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (r *Repository) Create(ctx context.Context, req *domain.Request) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO rms_resource_requests (`+cols+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			req.ID, req.ProjectID, req.ResourceType, req.Quantity, req.Region, req.Purpose, req.RequestedBy, req.Status,
			req.OperationID, req.FailureReason, req.Attempts, req.LastError, req.NextAttemptAt, req.Version,
			req.CreatedAt, req.UpdatedAt); err != nil {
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
			failure_reason=$5, attempts=$6, last_error=$7, next_attempt_at=$8, version=$9, updated_at=$10
			WHERE id=$1 AND version=$2`, req.ID, expectedVersion, req.Status, req.OperationID, req.FailureReason,
			req.Attempts, req.LastError, req.NextAttemptAt, req.Version, req.UpdatedAt)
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

func (r *Repository) Due(ctx context.Context, now time.Time, limit int) ([]domain.Request, error) {
	rows, err := r.DB.Q(ctx).Query(ctx, `SELECT `+cols+` FROM rms_resource_requests
		WHERE status IN ('PENDING','RUNNING') AND next_attempt_at <= $1
		ORDER BY next_attempt_at, id LIMIT $2 FOR UPDATE SKIP LOCKED`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Request
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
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

func (r *Repository) UpsertResources(ctx context.Context, rs []domain.Resource) error {
	for _, x := range rs {
		if _, err := r.DB.Q(ctx).Exec(ctx, `INSERT INTO rms_resources (rms_resource_id, project_id, request_id,
			resource_type, quantity, region, status, synced_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (rms_resource_id) DO UPDATE SET project_id=EXCLUDED.project_id,
			request_id=COALESCE(EXCLUDED.request_id, rms_resources.request_id), resource_type=EXCLUDED.resource_type,
			quantity=EXCLUDED.quantity, region=EXCLUDED.region, status=EXCLUDED.status, synced_at=EXCLUDED.synced_at`,
			x.RMSResourceID, x.ProjectID, x.RequestID, x.ResourceType, x.Quantity, x.Region, x.Status, x.SyncedAt); err != nil {
			return database.MapError(err, "resource projection")
		}
	}
	return nil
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

// RecordDrift follows the directory reconciliation pattern: open findings not
// seen in this pass are resolved, and each new finding gets one journal event.
func (r *Repository) RecordDrift(ctx context.Context, found []domain.Drift, m kernel.Meta) (int, error) {
	n := 0
	err := r.DB.Do(ctx, func(ctx context.Context) error {
		q := r.DB.Q(ctx)
		if _, err := q.Exec(ctx, `UPDATE rms_drift SET seen=false WHERE resolved_at IS NULL`); err != nil {
			return err
		}
		for _, d := range found {
			var isNew bool // xmax = 0 only for a freshly inserted row
			if err := q.QueryRow(ctx, `INSERT INTO rms_drift (kind, rms_resource_id, project_id, detected_at, seen)
				VALUES ($1,$2,$3,$4,true) ON CONFLICT (kind, rms_resource_id, project_id) WHERE resolved_at IS NULL
				DO UPDATE SET seen=true RETURNING (xmax = 0)`, d.Kind, d.RMSResourceID, d.ProjectID, m.Now).Scan(&isNew); err != nil {
				return database.MapError(err, "resource drift")
			}
			if !isNew {
				continue
			}
			ev := m.NewEvent("resource_projection", d.ProjectID, d.ProjectID, domain.EvDriftDetected,
				map[string]any{"kind": d.Kind, "rms_resource_id": d.RMSResourceID, "action": "review against RMS"})
			if err := r.DB.Append(ctx, []kernel.Event{ev}, nil); err != nil {
				return err
			}
			n++
		}
		_, err := q.Exec(ctx, `UPDATE rms_drift SET resolved_at=$1 WHERE resolved_at IS NULL AND NOT seen`, m.Now)
		return err
	})
	if err == nil {
		driftTotal.Add(float64(n))
	}
	return n, err
}
