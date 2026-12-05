package http

import (
	"net/http"

	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mapp "github.com/aice09/plm-platform/services/api/internal/membership/application"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
)

// Administrative endpoints for governance configuration (GOV-2, GOV-3). The application
// layer requires the plm-admin role and writes an audit entry for every change.

func (h *Handlers) listPolicies(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	items, err := h.Governance.ListPolicies(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

func (h *Handlers) getPolicy(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	v, err := h.Governance.GetPolicy(r.Context(), sub, gdomain.Kind(r.PathValue("kind")))
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

func (h *Handlers) setPolicy(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Steps  []gdomain.Step `json:"steps"`
		Reason string         `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	v, err := h.Governance.SetPolicy(r.Context(), sub, gdomain.Kind(r.PathValue("kind")), b.Steps, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

func (h *Handlers) createRole(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		mapp.RoleInput
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	role, err := h.Members.CreateRole(r.Context(), sub, b.RoleInput, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 201, role)
	return nil
}

func (h *Handlers) updateRole(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		mapp.RoleInput
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	role, err := h.Members.UpdateRole(r.Context(), sub, r.PathValue("key"), b.RoleInput, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, role)
	return nil
}

func (h *Handlers) deleteRole(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	reason, err := optionalReason(r)
	if err != nil {
		return err
	}
	if err := h.Members.DeleteRole(r.Context(), sub, r.PathValue("key"), reason); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// getOwner, setOwner and clearOwner administer the owner of an organization (ADR-0020, step 1).
func (h *Handlers) getOwner(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	o, err := h.Owners.Get(r.Context(), sub, kernel.ExternalRef(r.PathValue("org_id")))
	if err != nil {
		return err
	}
	writeJSON(w, 200, o)
	return nil
}

func (h *Handlers) setOwner(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		UserID kernel.ExternalRef `json:"user_id"`
		Reason string             `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	o, err := h.Owners.Set(r.Context(), sub, kernel.ExternalRef(r.PathValue("org_id")), b.UserID, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, o)
	return nil
}

func (h *Handlers) clearOwner(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	reason, err := optionalReason(r)
	if err != nil {
		return err
	}
	if err := h.Owners.Clear(r.Context(), sub, kernel.ExternalRef(r.PathValue("org_id")), reason); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// catalogEntry is the body of a classification or project type change.
type catalogEntry struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Reason string `json:"reason"`
}

func (h *Handlers) listCatalog(kind papp.CatalogKind) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
		items, err := h.Projects.ListCatalog(r.Context(), sub, kind)
		if err != nil {
			return err
		}
		writeJSON(w, 200, map[string]any{"items": items})
		return nil
	}
}

func (h *Handlers) createCatalog(kind papp.CatalogKind) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
		var b catalogEntry
		if err := decode(r, &b); err != nil {
			return err
		}
		e, err := h.Projects.CreateCatalogEntry(r.Context(), sub, kind, papp.CatalogEntry{Key: b.Key, Name: b.Name, Active: b.Active}, b.Reason)
		if err != nil {
			return err
		}
		writeJSON(w, 201, e)
		return nil
	}
}

func (h *Handlers) updateCatalog(kind papp.CatalogKind) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
		var b catalogEntry
		if err := decode(r, &b); err != nil {
			return err
		}
		e, err := h.Projects.UpdateCatalogEntry(r.Context(), sub, kind, r.PathValue("key"),
			papp.CatalogEntry{Name: b.Name, Active: b.Active}, b.Reason)
		if err != nil {
			return err
		}
		writeJSON(w, 200, e)
		return nil
	}
}
