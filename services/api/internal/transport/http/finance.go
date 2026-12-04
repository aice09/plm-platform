package http

import (
	"net/http"

	fapp "github.com/aice09/plm-platform/services/api/internal/finance/application"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

func (h *Handlers) budgets(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	at, err := parseTime(r.URL.Query().Get("at"), "at")
	if err != nil {
		return err
	}
	v, err := h.Finance.Budget(r.Context(), sub, id, at)
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

// requestBudgetChange answers 202 with the pending approval; the budget changes only when it is approved.
func (h *Handlers) requestBudgetChange(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		AmountMinor      int64  `json:"amount_minor"`
		Currency         string `json:"currency"`
		BaseVersion      int    `json:"base_version"`
		ImpactAssessment string `json:"impact_assessment"`
		Reason           string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	a, err := h.Finance.RequestBudgetChange(r.Context(), sub, id, fapp.BudgetChangeInput{AmountMinor: b.AmountMinor,
		Currency: b.Currency, BaseVersion: b.BaseVersion, ImpactAssessment: b.ImpactAssessment, Reason: b.Reason})
	if err != nil {
		return err
	}
	writeJSON(w, 202, a)
	return nil
}

func (h *Handlers) costAllocations(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	at, err := parseTime(r.URL.Query().Get("at"), "at")
	if err != nil {
		return err
	}
	items, err := h.Finance.Allocations(r.Context(), sub, id, at)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

// requestCostAllocation answers 202 with the pending approval; the lines must total 100%.
func (h *Handlers) requestCostAllocation(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Lines []struct {
			CostCenter   string `json:"cost_center"`
			DepartmentID string `json:"department_id"`
			BasisPoints  int    `json:"basis_points"`
		} `json:"lines"`
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	in := fapp.AllocationInput{Reason: b.Reason}
	for _, l := range b.Lines {
		in.Lines = append(in.Lines, fapp.AllocationLineInput{CostCenter: l.CostCenter,
			DepartmentID: kernel.ExternalRef(l.DepartmentID), BasisPoints: l.BasisPoints})
	}
	a, err := h.Finance.RequestAllocation(r.Context(), sub, id, in)
	if err != nil {
		return err
	}
	writeJSON(w, 202, a)
	return nil
}
