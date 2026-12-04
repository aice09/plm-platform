package organization

import (
	"context"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Reference is one use of a directory department by a live project.
type Reference struct {
	ProjectID    kernel.ID
	OwnerOrgID   kernel.ExternalRef
	DepartmentID kernel.ExternalRef
	Primary      bool
}

// Drift is an invalid reference: the department is gone or now belongs to another organization.
type Drift struct {
	Kind         string // department_missing | department_moved
	DepartmentID kernel.ExternalRef
	ProjectID    kernel.ID
}

// ReferenceStore is the port to PLM's own references and drift records.
type ReferenceStore interface {
	References(ctx context.Context) ([]Reference, error)
	// Record stores drift findings; only new ones produce a project event. It
	// resolves earlier findings that are no longer present.
	Record(ctx context.Context, found []Drift, m kernel.Meta) (newFindings int, err error)
}

type ReconcileResult struct{ Drift, Projects int }

// Reconcile compares PLM's department references with the directory. It never
// rewrites ownership: affected projects get a directory_drift_detected event
// that starts an impact review (spec §6).
func Reconcile(ctx context.Context, dir Directory, store ReferenceStore, clock kernel.Clock) (ReconcileResult, error) {
	refs, err := store.References(ctx)
	if err != nil {
		return ReconcileResult{}, err
	}
	depts := map[kernel.ExternalRef]*Department{}
	var found []Drift
	projects := map[kernel.ID]bool{}
	for _, r := range refs {
		d, seen := depts[r.DepartmentID]
		if !seen {
			dept, err := dir.Department(ctx, r.DepartmentID)
			switch {
			case kernel.CodeOf(err) == kernel.CodeNotFound:
				d = nil
			case err != nil:
				return ReconcileResult{}, err // directory down: report nothing rather than false drift
			default:
				d = &dept
			}
			depts[r.DepartmentID] = d
		}
		switch {
		case d == nil:
			found = append(found, Drift{Kind: "department_missing", DepartmentID: r.DepartmentID, ProjectID: r.ProjectID})
		case r.Primary && d.OrgID != r.OwnerOrgID:
			found = append(found, Drift{Kind: "department_moved", DepartmentID: r.DepartmentID, ProjectID: r.ProjectID})
		default:
			continue
		}
		projects[r.ProjectID] = true
	}
	_, err = store.Record(ctx, found, kernel.Meta{Actor: kernel.Actor{Service: "plm-reconciler"}, Now: clock.Now(),
		Reason: "directory reconciliation"})
	return ReconcileResult{Drift: len(found), Projects: len(projects)}, err
}
