package domain

import (
	"strconv"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// The closure checklist (spec section 13.1). Nothing is stored: each item is computed
// from facts the application layer reads at the moment of evaluation.

// Journal event types written by the closure checklist.
const (
	EvClosureChecklist = "closure_checklist_evaluated" // evaluated when the close executes
	EvClosureRefused   = "closure_refused"             // a close request was refused by the checklist
)

// CheckStatus is the outcome of one checklist item.
type CheckStatus string

const (
	CheckPass       CheckStatus = "pass"
	CheckFail       CheckStatus = "fail"        // the condition holds; a blocking item refuses the close
	CheckNotChecked CheckStatus = "not_checked" // the system could not look (for example RMS is disabled)
	CheckManual     CheckStatus = "manual"      // no model yet; a person must confirm
)

// ClosureFacts are the counts the checklist is computed from.
type ClosureFacts struct {
	ResourcesChecked          bool // false when RMS is not configured in this environment
	OpenResourceRequests      int  // resource requests that are PENDING or RUNNING
	ProjectedResources        int  // resources RMS reports for the project (no disposition is modelled)
	ActiveMemberships         int  // memberships effective now
	ActiveExternalMemberships int  // the subset held by people outside the organization
	PendingApprovals          int  // open approvals on the project, not counting the one being decided
}

// ChecklistItem is one closure check. Blocking items refuse the close when they fail.
type ChecklistItem struct {
	Key      string      `json:"key"`
	Source   string      `json:"source"`
	Blocking bool        `json:"blocking"`
	Status   CheckStatus `json:"status"`
	Reason   string      `json:"reason"`
}

// EvaluateClosure returns the checklist items in a fixed order.
func EvaluateClosure(f ClosureFacts) []ChecklistItem {
	resources := ChecklistItem{Key: "resources", Source: "spec 13.1 resource inventory and disposition", Blocking: true,
		Status: CheckPass, Reason: "no open resource requests and no allocated resources"}
	switch {
	case !f.ResourcesChecked:
		resources.Status, resources.Reason = CheckNotChecked, "resource management (RMS) is disabled here; resources were not checked"
	case f.OpenResourceRequests > 0 || f.ProjectedResources > 0:
		resources.Status = CheckFail
		resources.Reason = plural(f.OpenResourceRequests, "open resource request") + ", " +
			plural(f.ProjectedResources, "allocated resource") + "; no disposition is recorded for them"
	}

	access := ChecklistItem{Key: "access_and_grants", Source: "spec 13.1 access and external grant review", Blocking: true,
		Status: CheckPass, Reason: "no active memberships or external grants"}
	if f.ActiveMemberships > 0 {
		access.Status = CheckFail
		access.Reason = plural(f.ActiveMemberships, "active membership") + ", " +
			plural(f.ActiveExternalMemberships, "external grant") + "; end them before closing"
	}

	approvals := ChecklistItem{Key: "pending_approvals", Source: "spec 11 and 13.1 final approvals", Blocking: true,
		Status: CheckPass, Reason: "no other approval is pending"}
	if f.PendingApprovals > 0 {
		approvals.Status = CheckFail
		approvals.Reason = plural(f.PendingApprovals, "pending approval") + "; decide or cancel them first"
	}

	return []ChecklistItem{
		manual("deliverables", "spec 13.1 deliverable and acceptance status",
			"no deliverable model yet; confirm acceptance outside PLM"),
		manual("commitments", "spec 13.1 outstanding financial commitments",
			"commitments are not modelled yet (FIN-3); confirm none are outstanding"),
		resources,
		access,
		approvals,
		manual("retention_legal_hold", "spec 13.1 data retention and legal hold",
			"no retention or legal-hold model yet (AUD-3); confirm none applies"),
		manual("backup_snapshot", "spec 13.1 backup and snapshot requirements",
			"backup and snapshot rules are not modelled yet (OPS-2); confirm they are met"),
		manual("contractual_obligations", "spec 13.1 contractual and compliance obligations",
			"not modelled yet; confirm none remain open"),
	}
}

// NoteEvent journals an event that changes no state, such as a checklist evaluation.
func (p *Project) NoteEvent(typ string, payload any, m kernel.Meta) { p.record(m, typ, payload) }

// BlockingKeys lists the keys of blocking items that failed, in checklist order.
func BlockingKeys(items []ChecklistItem) []string {
	out := []string{} // [] not null on the wire
	for _, it := range items {
		if it.Blocking && it.Status == CheckFail {
			out = append(out, it.Key)
		}
	}
	return out
}

func manual(key, source, reason string) ChecklistItem {
	return ChecklistItem{Key: key, Source: source, Blocking: false, Status: CheckManual, Reason: reason}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
