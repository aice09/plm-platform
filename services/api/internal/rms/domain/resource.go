package domain

import (
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Resource is a resource as RMS reports it, and its PLM projection (read model).
type Resource struct {
	RMSResourceID string     `json:"rms_resource_id"`
	ProjectID     kernel.ID  `json:"project_id"`
	RequestID     *kernel.ID `json:"request_id,omitempty"`
	ResourceType  string     `json:"resource_type"`
	Quantity      int64      `json:"quantity"`
	Region        string     `json:"region"`
	Status        string     `json:"status"`
	SyncedAt      time.Time  `json:"synced_at"`
}

// Operation is RMS's view of one asynchronous operation.
type Operation struct {
	ID        string
	State     Status
	Reason    string     // set by RMS when the operation failed
	Resources []Resource // allocations reported when it succeeded
}

// Decision is RMS's answer to a quota and capacity check.
type Decision struct {
	Allowed bool
	Reason  string
}

// EvDriftDetected is the journal event for a new reconciliation finding.
const EvDriftDetected = "resource_drift_detected"

// EvDriftResolved is the journal event for a project_conflict an administrator closed, with its reason.
const EvDriftResolved = "resource_drift_resolved"

// Drift kinds recorded by reconciliation.
const (
	DriftMissingInRMS  = "missing_in_rms" // PLM has a projection that RMS no longer reports
	DriftUnknownToPLM  = "unknown_to_plm" // RMS reports a resource PLM has no projection for
	DriftStateMismatch = "state_mismatch" // both sides know the resource but disagree
	// DriftProjectConflict: RMS reports a resource that another project already owns.
	DriftProjectConflict = "project_conflict"
)

// Drift is one divergence between the PLM projection and RMS.
type Drift struct {
	Kind          string
	RMSResourceID string
	ProjectID     kernel.ID
}

// Compare sets one project's projections against what RMS reports. RMS is
// authoritative, so refresh holds the RMS values to apply to mismatched
// projections. Missing and unknown resources are only recorded; PLM never
// creates or deletes projections on its own.
func Compare(projectID kernel.ID, local, remote []Resource, now time.Time) (drift []Drift, refresh []Resource) {
	byID := make(map[string]Resource, len(remote))
	for _, r := range remote {
		byID[r.RMSResourceID] = r
	}
	seen := make(map[string]bool, len(local))
	for _, l := range local {
		seen[l.RMSResourceID] = true
		r, ok := byID[l.RMSResourceID]
		if !ok {
			drift = append(drift, Drift{Kind: DriftMissingInRMS, RMSResourceID: l.RMSResourceID, ProjectID: projectID})
			continue
		}
		if r.Status == l.Status && r.Quantity == l.Quantity && r.Region == l.Region && r.ResourceType == l.ResourceType {
			continue
		}
		drift = append(drift, Drift{Kind: DriftStateMismatch, RMSResourceID: l.RMSResourceID, ProjectID: projectID})
		r.ProjectID, r.RequestID, r.SyncedAt = projectID, l.RequestID, now
		refresh = append(refresh, r)
	}
	for _, r := range remote {
		if !seen[r.RMSResourceID] {
			drift = append(drift, Drift{Kind: DriftUnknownToPLM, RMSResourceID: r.RMSResourceID, ProjectID: projectID})
		}
	}
	return drift, refresh
}
