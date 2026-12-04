// Package postgres implements organization.ReferenceStore.
package postgres

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

var driftTotal = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_reconciliation_drift_total",
	Help: "Directory references found invalid by reconciliation (new findings only)."})

func init() { prometheus.MustRegister(driftTotal) }

// Store reads references and records drift. Clock supplies business time for
// the "still valid" check on participations.
type Store struct {
	DB    *database.DB
	Clock kernel.Clock
}

var _ organization.ReferenceStore = (*Store)(nil)

func (s *Store) References(ctx context.Context) ([]organization.Reference, error) {
	rows, err := s.DB.Q(ctx).Query(ctx, `
		SELECT p.id, p.owner_organization_id, p.primary_department_id, true FROM projects p
		 WHERE p.status NOT IN ('CLOSED','ARCHIVED','REJECTED','CANCELLED','SPLIT','MERGED')
		UNION ALL
		SELECT p.id, p.owner_organization_id, d.department_id, false FROM projects p
		  JOIN project_department_participation d ON d.project_id=p.id AND (d.valid_until IS NULL OR d.valid_until > $1)
		 WHERE p.status NOT IN ('CLOSED','ARCHIVED','REJECTED','CANCELLED','SPLIT','MERGED')`, s.Clock.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []organization.Reference
	for rows.Next() {
		var r organization.Reference
		if err := rows.Scan(&r.ProjectID, &r.OwnerOrgID, &r.DepartmentID, &r.Primary); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Record(ctx context.Context, found []organization.Drift, m kernel.Meta) (int, error) {
	n := 0
	err := s.DB.Do(ctx, func(ctx context.Context) error {
		q := s.DB.Q(ctx)
		if _, err := q.Exec(ctx, `UPDATE directory_drift SET seen=false WHERE resolved_at IS NULL`); err != nil {
			return err
		}
		for _, d := range found {
			var isNew bool // xmax = 0 only for a freshly inserted row
			if err := q.QueryRow(ctx, `INSERT INTO directory_drift (kind, department_id, project_id, detected_at, seen)
				VALUES ($1,$2,$3,$4,true) ON CONFLICT (kind, department_id, project_id) WHERE resolved_at IS NULL
				DO UPDATE SET seen=true RETURNING (xmax = 0)`, d.Kind, d.DepartmentID, d.ProjectID, m.Now).Scan(&isNew); err != nil {
				return err
			}
			if !isNew {
				continue
			}
			ev := m.NewEvent("directory", d.ProjectID, d.ProjectID, "directory_drift_detected",
				map[string]any{"kind": d.Kind, "department_id": d.DepartmentID, "action": "impact review required"})
			if err := s.DB.Append(ctx, []kernel.Event{ev}, nil); err != nil {
				return err
			}
			n++
		}
		_, err := q.Exec(ctx, `UPDATE directory_drift SET resolved_at=$1 WHERE resolved_at IS NULL AND NOT seen`, m.Now)
		return err
	})
	if err == nil {
		driftTotal.Add(float64(n))
	}
	return n, err
}
