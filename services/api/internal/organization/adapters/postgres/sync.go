package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// syncLockKey is the advisory lock that lets one directory sync run at a time. It differs from the migration lock.
const syncLockKey = 7_311_602_120

var lastSuccess = prometheus.NewGauge(prometheus.GaugeOpts{Name: "plm_directory_sync_last_success_timestamp_seconds",
	Help: "Unix time when the last directory sync succeeded; 0 when none has."})

func init() { prometheus.MustRegister(lastSuccess) }

// SyncStore implements application.SyncStore over directory_sync_runs and the directory_* tables.
type SyncStore struct {
	DB *database.DB
}

var _ application.SyncStore = (*SyncStore)(nil)

// TryLock takes the sync lock on a connection of its own, so it is held for the whole run and not tied to a
// transaction. If the unlock fails, the connection is closed: the server then drops the lock with the session.
func (s *SyncStore) TryLock(ctx context.Context) (func(), bool, error) {
	conn, err := s.DB.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var got bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", syncLockKey).Scan(&got); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !got {
		conn.Release()
		return nil, false, nil
	}
	release := func() {
		bg := context.WithoutCancel(ctx)
		if _, err := conn.Exec(bg, "SELECT pg_advisory_unlock($1)", syncLockKey); err != nil {
			_ = conn.Hijack().Close(bg)
			return
		}
		conn.Release()
	}
	return release, true, nil
}

func (s *SyncStore) Pending(ctx context.Context) (bool, time.Time, error) {
	var requested bool
	var last time.Time
	err := s.DB.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM directory_sync_runs WHERE status = 'REQUESTED'),
		COALESCE((SELECT max(started_at) FROM directory_sync_runs WHERE status <> 'REQUESTED'), 'epoch'::timestamptz)`).
		Scan(&requested, &last)
	return requested, last, err
}

func (s *SyncStore) Begin(ctx context.Context, started time.Time) (kernel.ID, error) {
	var id kernel.ID
	err := s.DB.Do(ctx, func(ctx context.Context) error {
		q := s.DB.Q(ctx)
		// The lock is held, so a RUNNING row can only come from a worker that stopped: that run failed.
		if _, err := q.Exec(ctx, `UPDATE directory_sync_runs SET status = 'FAILED', error_code = 'internal', finished_at = $1
			WHERE status = 'RUNNING'`, started); err != nil {
			return err
		}
		err := q.QueryRow(ctx, `UPDATE directory_sync_runs SET status = 'RUNNING', started_at = $1
			WHERE id = (SELECT id FROM directory_sync_runs WHERE status = 'REQUESTED' ORDER BY started_at
				LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id`, started).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) { // scheduled run: no request was waiting
			id = kernel.NewID()
			_, err = q.Exec(ctx, `INSERT INTO directory_sync_runs (id, started_at, status) VALUES ($1, $2, 'RUNNING')`,
				id, started)
		}
		return err
	})
	return id, err
}

// Apply writes the snapshot in one transaction. A row whose fields are unchanged only has seen_at moved. A row that
// the snapshot did not name is deactivated, never deleted.
func (s *SyncStore) Apply(ctx context.Context, id kernel.ID, started, finished time.Time, snap application.Snapshot, maxRemovedPercent int) (application.Counts, error) {
	var c application.Counts
	err := s.DB.Do(ctx, func(ctx context.Context) error {
		q := s.DB.Q(ctx)
		// Take the source lock and re-read the mode: a switch to local during the read must not let this run
		// deactivate rows that local administration has since created. The run then fails as internal.
		if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", sourceLockKey); err != nil {
			return err
		}
		var local bool
		if err := q.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM directory_source WHERE mode = 'local')").Scan(&local); err != nil {
			return err
		}
		if local {
			return application.ErrLocalMode
		}
		if err := checkRemovals(ctx, q, snap.Users, maxRemovedPercent); err != nil {
			return err
		}
		orgIDs := make([]string, 0, len(snap.Orgs))
		for _, o := range snap.Orgs {
			kind, err := upsertOrg(ctx, q, o, started)
			if err != nil {
				return database.MapError(err, "directory organization")
			}
			countKind(&c, kind)
			orgIDs = append(orgIDs, string(o.ID))
		}
		deptIDs := make([]string, 0, len(snap.Depts))
		for _, d := range snap.Depts {
			kind, err := upsertDept(ctx, q, d, started)
			if err != nil {
				return database.MapError(err, "directory department")
			}
			countKind(&c, kind)
			deptIDs = append(deptIDs, string(d.ID))
		}
		userIDs := make([]string, 0, len(snap.Users))
		for _, u := range snap.Users {
			kind, err := upsertUser(ctx, q, u, started)
			if err != nil {
				return database.MapError(err, "directory user")
			}
			countKind(&c, kind)
			userIDs = append(userIDs, string(u.ID))
		}
		// Rows the upserts left unchanged still count as seen in this run.
		seen := []struct {
			table string
			ids   []string
		}{{"directory_organizations", orgIDs}, {"directory_departments", deptIDs}, {"directory_users", userIDs}}
		for _, s := range seen {
			if _, err := q.Exec(ctx, "UPDATE "+s.table+" SET seen_at = $1 WHERE id = ANY($2)", started, s.ids); err != nil {
				return err
			}
		}
		// A row the snapshot does not name is deactivated. The test is by ID, not by seen_at against the run's
		// start time: two runs can share a timestamp, and then a time test would miss the row.
		for _, s := range seen {
			tag, err := q.Exec(ctx, "UPDATE "+s.table+" SET active = false, updated_at = $2 WHERE active AND NOT (id = ANY($1))",
				s.ids, finished)
			if err != nil {
				return err
			}
			c.Deactivated += int(tag.RowsAffected())
		}
		tag, err := q.Exec(ctx, `UPDATE directory_sync_runs SET status = 'SUCCEEDED', finished_at = $2,
			added = $3, updated = $4, deactivated = $5 WHERE id = $1 AND status = 'RUNNING'`,
			id, finished, c.Added, c.Updated, c.Deactivated)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("directory sync run is not running")
		}
		return nil
	})
	if err != nil {
		return application.Counts{}, err
	}
	lastSuccess.Set(float64(finished.Unix()))
	return c, nil
}

// checkRemovals is the bulk-removal guard. Before any write, it counts the active users the snapshot would take
// away (missing from it, or present but locked) or strip of their organization (their department is missing, as in
// a partial read of the departments), and refuses the run when they exceed the floor and the percentage, or when
// they are every active user (unless the percentage is 100).
func checkRemovals(ctx context.Context, q database.Querier, users []organization.User, maxPercent int) error {
	kept := make([]string, 0, len(users))
	var orgless []string
	for _, u := range users {
		if u.Active {
			kept = append(kept, string(u.ID))
			if u.OrgID == "" {
				orgless = append(orgless, string(u.ID))
			}
		}
	}
	var active, removed int
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE active), count(*) FILTER (WHERE active AND
			(NOT (id = ANY($1)) OR (organization_id <> '' AND id = ANY($2))))
		FROM directory_users`, kept, orgless).Scan(&active, &removed); err != nil {
		return err
	}
	// Removing every active user is refused whatever the floor: in a small directory it is how a source with
	// other IDs (a wrong base DN, a mapping difference) shows, and it would leave no administrator.
	all := active > 0 && removed == active && maxPercent < 100
	if all || (removed > application.RemovalFloor && removed*100 > maxPercent*active) {
		return &organization.SourceError{Code: organization.SyncTooManyRemovals,
			Err: kernel.Errf(kernel.CodeValidation, "the sync would deactivate or strip the organization of %d of %d active users", removed, active)}
	}
	return nil
}

// countKind adds one upsert outcome to the run counts.
func countKind(c *application.Counts, kind string) {
	switch kind {
	case "added":
		c.Added++
	case "updated":
		c.Updated++
	}
}

// The upserts write a row only when a field differs (the WHERE clause), so an unchanged row returns no row and
// is not touched. RETURNING (xmax = 0) tells an insert from an update.

func upsertOrg(ctx context.Context, q database.Querier, o organization.Organization, at time.Time) (string, error) {
	var inserted bool
	err := q.QueryRow(ctx, `INSERT INTO directory_organizations (id, name, active, updated_at, seen_at)
		VALUES ($1, $2, true, $3, $3)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, active = true, updated_at = EXCLUDED.updated_at,
			seen_at = EXCLUDED.seen_at
		WHERE (directory_organizations.name, directory_organizations.active) IS DISTINCT FROM (EXCLUDED.name, true)
		RETURNING (xmax = 0)`, string(o.ID), o.Name, at).Scan(&inserted)
	return kindOf(inserted, err)
}

func upsertDept(ctx context.Context, q database.Querier, d organization.Department, at time.Time) (string, error) {
	var inserted bool
	err := q.QueryRow(ctx, `INSERT INTO directory_departments (id, organization_id, name, active, updated_at, seen_at)
		VALUES ($1, $2, $3, true, $4, $4)
		ON CONFLICT (id) DO UPDATE SET organization_id = EXCLUDED.organization_id, name = EXCLUDED.name, active = true,
			updated_at = EXCLUDED.updated_at, seen_at = EXCLUDED.seen_at
		WHERE (directory_departments.organization_id, directory_departments.name, directory_departments.active)
			IS DISTINCT FROM (EXCLUDED.organization_id, EXCLUDED.name, true)
		RETURNING (xmax = 0)`, string(d.ID), string(d.OrgID), d.Name, at).Scan(&inserted)
	return kindOf(inserted, err)
}

func upsertUser(ctx context.Context, q database.Querier, u organization.User, at time.Time) (string, error) {
	var inserted bool
	err := q.QueryRow(ctx, `INSERT INTO directory_users (id, username, display_name, organization_id, department_id,
			relationship, active, updated_at, seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, $8, $7, $7)
		ON CONFLICT (id) DO UPDATE SET username = EXCLUDED.username, display_name = EXCLUDED.display_name,
			organization_id = EXCLUDED.organization_id, department_id = EXCLUDED.department_id,
			relationship = EXCLUDED.relationship, active = EXCLUDED.active, updated_at = EXCLUDED.updated_at, seen_at = EXCLUDED.seen_at
		WHERE (directory_users.username, directory_users.display_name, directory_users.organization_id,
			directory_users.department_id, directory_users.relationship, directory_users.active)
			IS DISTINCT FROM (EXCLUDED.username, EXCLUDED.display_name, EXCLUDED.organization_id,
			EXCLUDED.department_id, EXCLUDED.relationship, EXCLUDED.active)
		RETURNING (xmax = 0)`, string(u.ID), u.Username, u.DisplayName, string(u.OrgID), string(u.DepartmentID),
		u.Relationship, at, u.Active).Scan(&inserted)
	return kindOf(inserted, err)
}

// kindOf names an upsert outcome: "added", "updated", or "" when the row was unchanged (no row returned).
func kindOf(inserted bool, err error) (string, error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	case inserted:
		return "added", nil
	}
	return "updated", nil
}

// Fail marks a run FAILED with a code. Only the code is stored.
func (s *SyncStore) Fail(ctx context.Context, id kernel.ID, finished time.Time, code string) error {
	_, err := s.DB.Q(ctx).Exec(ctx, `UPDATE directory_sync_runs SET status = 'FAILED', error_code = $2, finished_at = $3
		WHERE id = $1 AND status = 'RUNNING'`, id, code, finished)
	return err
}

// Request inserts a REQUESTED run, or returns the one already waiting. The partial unique index allows only one.
func (s *SyncStore) Request(ctx context.Context, now time.Time) (kernel.ID, error) {
	q := s.DB.Q(ctx)
	for try := 0; try < 3; try++ {
		id := kernel.NewID()
		var got kernel.ID
		err := q.QueryRow(ctx, `INSERT INTO directory_sync_runs (id, started_at, status) VALUES ($1, $2, 'REQUESTED')
			ON CONFLICT (status) WHERE status = 'REQUESTED' DO NOTHING RETURNING id`, id, now).Scan(&got)
		if err == nil {
			return got, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return kernel.ID{}, database.MapError(err, "directory sync request")
		}
		err = q.QueryRow(ctx, `SELECT id FROM directory_sync_runs WHERE status = 'REQUESTED'`).Scan(&got)
		if err == nil {
			return got, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return kernel.ID{}, err
		}
		// The worker claimed the waiting run in between: insert again.
	}
	return kernel.ID{}, kernel.Errf(kernel.CodeRetryLater, "directory sync request is busy; retry")
}

// Runs returns the latest runs, newest first.
func (s *SyncStore) Runs(ctx context.Context, limit int) ([]application.SyncRun, error) {
	rows, err := s.DB.Q(ctx).Query(ctx, `SELECT id, started_at, finished_at, status, COALESCE(error_code, ''),
		added, updated, deactivated FROM directory_sync_runs ORDER BY started_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.SyncRun{}
	for rows.Next() {
		var r application.SyncRun
		if err := rows.Scan(&r.ID, &r.StartedAt, &r.FinishedAt, &r.Status, &r.ErrorCode, &r.Added, &r.Updated,
			&r.Deactivated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LastSucceeded returns when the last successful run finished, or the zero time.
func (s *SyncStore) LastSucceeded(ctx context.Context) (time.Time, error) {
	var t *time.Time
	err := s.DB.Q(ctx).QueryRow(ctx, `SELECT max(finished_at) FROM directory_sync_runs WHERE status = 'SUCCEEDED'`).Scan(&t)
	if err != nil || t == nil {
		return time.Time{}, err
	}
	return *t, nil
}

// MeasureFreshness exports the last successful run as a gauge (0 when none has succeeded), for the stale-sync alert.
func (s *SyncStore) MeasureFreshness(ctx context.Context) error {
	t, err := s.LastSucceeded(ctx)
	if err != nil {
		return err
	}
	if t.IsZero() {
		lastSuccess.Set(0)
		return nil
	}
	lastSuccess.Set(float64(t.Unix()))
	return nil
}
