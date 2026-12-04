package http

import (
	"net/http"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	rmsdomain "github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// Resource requests (spec 10, 18.3). Every handler answers 503 while RMS is not
// configured, through Service.Require. The POST is idempotent through the
// Idempotency-Key header, which the server applies to every POST route.

func (h *Handlers) listResourceRequests(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if err := h.RMS.Require(); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	items, err := h.RMS.List(r.Context(), sub, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

func (h *Handlers) createResourceRequest(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if err := h.RMS.Require(); err != nil {
		return err
	}
	var b struct {
		ResourceType string `json:"resource_type"`
		Quantity     int64  `json:"quantity"`
		Region       string `json:"region"`
		Purpose      string `json:"purpose"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	req, err := h.RMS.Create(r.Context(), sub, id, rmsdomain.Input{ResourceType: b.ResourceType, Quantity: b.Quantity,
		Region: b.Region, Purpose: b.Purpose})
	if err != nil {
		return err
	}
	writeJSON(w, 202, req) // accepted: RMS processes the request asynchronously
	return nil
}

func (h *Handlers) getResourceRequest(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if err := h.RMS.Require(); err != nil {
		return err
	}
	reqID, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	req, err := h.RMS.Get(r.Context(), sub, id, reqID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, req)
	return nil
}

func (h *Handlers) listResources(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if err := h.RMS.Require(); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	items, err := h.RMS.Resources(r.Context(), sub, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

// resolveResourceConflict closes a project_conflict finding (RMS-3). Administrators only; the reason is required
// and is journalled with the resolution.
func (h *Handlers) resolveResourceConflict(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if err := h.RMS.Require(); err != nil {
		return err
	}
	var b struct {
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	resource := r.PathValue("rms_resource_id")
	if err := h.RMS.ResolveConflict(r.Context(), sub, id, resource, b.Reason); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"project_id": id, "rms_resource_id": resource,
		"kind": rmsdomain.DriftProjectConflict, "status": "RESOLVED"})
	return nil
}
