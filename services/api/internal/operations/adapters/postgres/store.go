// Package postgres reads the operations counts with plain SELECTs: no locks, no writes.
package postgres

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/operations/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// Store is the PostgreSQL adapter of the operations port.
type Store struct {
	DB *database.DB
}

// Counts reads every figure in one statement. Outbox pending and failed are disjoint: a failed row has a
// last_error and is not counted as pending, nor in the oldest pending age. A failed row is retried, not abandoned. RMS counts are the PENDING and FAILED request statuses.
func (s *Store) Counts(ctx context.Context) (application.Counts, error) {
	var c application.Counts
	var oldest, succeeded *time.Time
	err := s.DB.Q(ctx).QueryRow(ctx, `SELECT
		(SELECT count(*) FROM outbox WHERE delivered_at IS NULL AND last_error = ''),
		(SELECT count(*) FROM outbox WHERE delivered_at IS NULL AND last_error <> ''),
		(SELECT min(created_at) FROM outbox WHERE delivered_at IS NULL AND last_error = ''),
		(SELECT count(*) FROM rms_resource_requests WHERE status = 'PENDING'),
		(SELECT count(*) FROM rms_resource_requests WHERE status = 'FAILED'),
		(SELECT count(*) FROM directory_drift WHERE resolved_at IS NULL),
		(SELECT count(*) FROM project_members WHERE sharing_notice_pending),
		(SELECT max(finished_at) FROM directory_sync_runs WHERE status = 'SUCCEEDED'),
		COALESCE((SELECT status FROM directory_sync_runs WHERE status IN ('SUCCEEDED', 'FAILED')
			ORDER BY started_at DESC LIMIT 1), ''),
		COALESCE((SELECT error_code FROM directory_sync_runs WHERE status IN ('SUCCEEDED', 'FAILED')
			ORDER BY started_at DESC LIMIT 1), '')`).
		Scan(&c.OutboxPending, &c.OutboxFailed, &oldest, &c.RMSPending, &c.RMSFailed, &c.DriftOpen, &c.SharingNoticesOwed,
			&succeeded, &c.DirectoryStatus, &c.DirectoryErrorCode)
	if err != nil {
		return application.Counts{}, err
	}
	if oldest != nil {
		c.OldestPending = *oldest
	}
	if succeeded != nil {
		c.DirectorySucceeded = *succeeded
	}
	return c, nil
}
