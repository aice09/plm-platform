package http

import (
	"net/http"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	oapp "github.com/aice09/plm-platform/services/api/internal/organization/application"
)

// Local directory administration (ORG-5, ADR-0021). Writes need the stored source in local mode; the application
// layer checks that and the administrator role. The lists show inactive rows too, for administrators and auditors.

// requiredActive is the active flag of an update. It is required: an omitted flag must not deactivate a row.
func requiredActive(v *bool) (bool, error) {
	if v == nil {
		return false, kernel.Errf(kernel.CodeValidation, "active is required: true or false")
	}
	return *v, nil
}

func (h *Handlers) localOrganizations(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	items, truncated, err := h.DirectoryLocal.Organizations(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "truncated": truncated})
	return nil
}

func (h *Handlers) localDepartments(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	items, truncated, err := h.DirectoryLocal.Departments(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "truncated": truncated})
	return nil
}

func (h *Handlers) localUsers(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	items, truncated, err := h.DirectoryLocal.Users(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "truncated": truncated})
	return nil
}

func (h *Handlers) createLocalOrganization(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	o, err := h.DirectoryLocal.CreateOrganization(r.Context(), sub, oapp.OrganizationInput{Name: b.Name}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, o)
	return nil
}

func (h *Handlers) updateLocalOrganization(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Name   string `json:"name"`
		Active *bool  `json:"active"`
		Reason string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	active, err := requiredActive(b.Active)
	if err != nil {
		return err
	}
	o, err := h.DirectoryLocal.UpdateOrganization(r.Context(), sub, kernel.ExternalRef(r.PathValue("id")),
		oapp.OrganizationInput{Name: b.Name, Active: active}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, o)
	return nil
}

func (h *Handlers) createLocalDepartment(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		OrganizationID kernel.ExternalRef `json:"organization_id"`
		Name           string             `json:"name"`
		Reason         string             `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	d, err := h.DirectoryLocal.CreateDepartment(r.Context(), sub, oapp.DepartmentInput{OrgID: b.OrganizationID, Name: b.Name}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, d)
	return nil
}

func (h *Handlers) updateLocalDepartment(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		OrganizationID kernel.ExternalRef `json:"organization_id"`
		Name           string             `json:"name"`
		Active         *bool              `json:"active"`
		Reason         string             `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	active, err := requiredActive(b.Active)
	if err != nil {
		return err
	}
	d, err := h.DirectoryLocal.UpdateDepartment(r.Context(), sub, kernel.ExternalRef(r.PathValue("id")),
		oapp.DepartmentInput{OrgID: b.OrganizationID, Name: b.Name, Active: active}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, d)
	return nil
}

func (h *Handlers) createLocalUser(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Username     string             `json:"username"`
		DisplayName  string             `json:"display_name"`
		DepartmentID kernel.ExternalRef `json:"department_id"`
		Relationship string             `json:"relationship"`
		Reason       string             `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	u, err := h.DirectoryLocal.CreateUser(r.Context(), sub, oapp.UserInput{Username: b.Username, DisplayName: b.DisplayName,
		DepartmentID: b.DepartmentID, Relationship: b.Relationship}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, u)
	return nil
}

func (h *Handlers) updateLocalUser(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		DisplayName  string             `json:"display_name"`
		DepartmentID kernel.ExternalRef `json:"department_id"`
		Relationship string             `json:"relationship"`
		Active       *bool              `json:"active"`
		Reason       string             `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	active, err := requiredActive(b.Active)
	if err != nil {
		return err
	}
	u, err := h.DirectoryLocal.UpdateUser(r.Context(), sub, kernel.ExternalRef(r.PathValue("id")), oapp.UserInput{
		DisplayName: b.DisplayName, DepartmentID: b.DepartmentID, Relationship: b.Relationship, Active: active}, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, u)
	return nil
}
