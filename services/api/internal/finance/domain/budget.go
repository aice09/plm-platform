// Package domain is the Finance bounded context (spec §8, §9): a project's
// budget with original and revised versions, and effective-dated cost
// allocations by cost center. Budget is a financial limit, never a capacity
// quota; RMS owns quotas.
package domain

import (
	"regexp"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const (
	BudgetAggregate     = "budget"
	AllocationAggregate = "cost_allocation"
)

// Event types (published as plm.project.<type>.v1).
const (
	EvBudgetChanged         = "budget_changed"
	EvCostAllocationChanged = "cost_allocation_changed"
)

// Version kinds. The first version is the original approved budget.
const (
	KindOriginal = "ORIGINAL"
	KindRevised  = "REVISED"
)

const maxImpact = 2000

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

// ValidCurrency checks the shape of an ISO 4217 alphabetic code. Assumption: the
// code is not checked against the ISO list and minor units are not validated.
func ValidCurrency(code string) bool { return currencyRE.MatchString(code) }

// BudgetVersion is one approved amount. Versions are append-only.
type BudgetVersion struct {
	BudgetID         kernel.ID `json:"budget_id"`
	VersionNo        int       `json:"version_no"`
	Kind             string    `json:"kind"`
	AmountMinor      int64     `json:"amount_minor"`
	Currency         string    `json:"currency"`
	EffectiveFrom    time.Time `json:"effective_from"`
	ApprovalRef      string    `json:"approval_ref"`
	Reason           string    `json:"reason"`
	ImpactAssessment string    `json:"impact_assessment"`
	CreatedAt        time.Time `json:"created_at"`
}

// Change is a proposed budget amount. BaseVersion is the version the requester
// saw (0 when the project has no budget yet), so a stale change is refused.
type Change struct {
	AmountMinor      int64
	Currency         string
	BaseVersion      int
	ImpactAssessment string
}

// Budget is the financial envelope of one project. It is never deleted, and no
// version is rewritten: a change adds the next version.
type Budget struct {
	ID        kernel.ID
	ProjectID kernel.ID
	Currency  string
	Version   int64 // aggregate version, for optimistic locking
	Versions  []BudgetVersion

	pending []kernel.Event
}

func (b *Budget) PendingEvents() []kernel.Event { return b.pending }
func (b *Budget) ClearEvents()                  { b.pending = nil }

// Originate creates the original approved budget (version 1). Approval is required.
func Originate(projectID kernel.ID, c Change, m kernel.Meta) (*Budget, error) {
	if err := validateChange(c, m); err != nil {
		return nil, err
	}
	if c.BaseVersion != 0 {
		return nil, kernel.Errf(kernel.CodeConflict, "the project has no budget yet; base_version must be 0")
	}
	b := &Budget{ID: kernel.NewID(), ProjectID: projectID, Currency: c.Currency, Version: 1}
	b.appendVersion(KindOriginal, c, m)
	return b, nil
}

// Revise adds the next version. The currency is fixed for the life of the budget,
// the change must be against the current version and must alter the amount.
func (b *Budget) Revise(c Change, m kernel.Meta) error {
	if err := validateChange(c, m); err != nil {
		return err
	}
	cur := b.Current()
	switch {
	case cur == nil:
		return kernel.Errf(kernel.CodeConflict, "the project has no budget yet; originate it first")
	case c.Currency != b.Currency:
		return kernel.Errf(kernel.CodeValidation, "a budget keeps its currency (%s)", b.Currency)
	case c.BaseVersion != cur.VersionNo:
		return kernel.Errf(kernel.CodeConflict, "the budget changed since the request (now version %d); submit it again", cur.VersionNo)
	case c.AmountMinor == cur.AmountMinor:
		return kernel.Errf(kernel.CodeValidation, "the revised amount equals the current approved amount")
	}
	b.Version++
	b.appendVersion(KindRevised, c, m)
	return nil
}

// Current returns the latest version, or nil before the original exists.
func (b *Budget) Current() *BudgetVersion {
	if len(b.Versions) == 0 {
		return nil
	}
	return &b.Versions[len(b.Versions)-1]
}

// VersionsAt returns the versions in effect at instant at, oldest first.
func (b *Budget) VersionsAt(at time.Time) []BudgetVersion {
	out := []BudgetVersion{}
	for _, v := range b.Versions {
		if !v.EffectiveFrom.After(at) {
			out = append(out, v)
		}
	}
	return out
}

func (b *Budget) appendVersion(kind string, c Change, m kernel.Meta) {
	v := BudgetVersion{BudgetID: b.ID, VersionNo: len(b.Versions) + 1, Kind: kind, AmountMinor: c.AmountMinor,
		Currency: c.Currency, EffectiveFrom: m.Now, ApprovalRef: m.ApprovalRef, Reason: m.Reason,
		ImpactAssessment: strings.TrimSpace(c.ImpactAssessment), CreatedAt: m.Now}
	b.Versions = append(b.Versions, v)
	b.pending = append(b.pending, m.NewEvent(BudgetAggregate, b.ID, b.ProjectID, EvBudgetChanged,
		map[string]any{"version": v}))
}

func validateChange(c Change, m kernel.Meta) error {
	impact := strings.TrimSpace(c.ImpactAssessment)
	switch {
	case c.AmountMinor <= 0:
		return kernel.Errf(kernel.CodeValidation, "amount must be a positive number of minor units")
	case !ValidCurrency(c.Currency):
		return kernel.Errf(kernel.CodeValidation, "currency must be an ISO 4217 alphabetic code")
	case c.BaseVersion < 0:
		return kernel.Errf(kernel.CodeValidation, "base_version cannot be negative")
	case impact == "" || len(impact) > maxImpact:
		return kernel.Errf(kernel.CodeValidation, "an impact assessment is required (max %d characters)", maxImpact)
	case strings.TrimSpace(m.Reason) == "":
		return kernel.Errf(kernel.CodeValidation, "a reason is required")
	case m.ApprovalRef == "":
		return kernel.Errf(kernel.CodeApprovalRequired, "a budget change requires an approval")
	}
	return nil
}
