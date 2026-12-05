package http

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	fapp "github.com/aice09/plm-platform/services/api/internal/finance/application"
	gapp "github.com/aice09/plm-platform/services/api/internal/governance/application"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mapp "github.com/aice09/plm-platform/services/api/internal/membership/application"
	opsapp "github.com/aice09/plm-platform/services/api/internal/operations/application"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	oapp "github.com/aice09/plm-platform/services/api/internal/organization/application"
	ptapp "github.com/aice09/plm-platform/services/api/internal/participation/application"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	rmsapp "github.com/aice09/plm-platform/services/api/internal/rms/application"
)

// ChainVerifier checks the tamper-evident journal of a project.
type ChainVerifier interface {
	VerifyChain(ctx context.Context, projectID kernel.ID) (*kernel.ID, int, error)
}

// HealthCheck reports the status of one dependency.
type HealthCheck func(ctx context.Context) error

type Handlers struct {
	Projects        *papp.Service
	Members         *mapp.Service
	Department      *ptapp.Service
	Finance         *fapp.Service
	Governance      *gapp.Service
	RMS             *rmsapp.Service
	Owners          *oapp.Service
	Ops             *opsapp.Service
	DirectorySync   *oapp.SyncService
	DirectorySource *oapp.SourceService
	DirectoryLocal  *oapp.LocalService
	Directory       organization.Directory
	Chain           ChainVerifier
	Integration     map[string]HealthCheck
	Cursors         *CursorCodec
	Log             *slog.Logger
}

func (h *Handlers) routes(mux *http.ServeMux, a func(handlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /v1/me", a(h.me))
	mux.HandleFunc("GET /v1/projects", a(h.listProjects))
	mux.HandleFunc("POST /v1/projects", a(h.createProject))
	mux.HandleFunc("GET /v1/projects/{ref}", a(h.getProject))
	mux.HandleFunc("PATCH /v1/projects/{ref}", a(h.updateProject))
	mux.HandleFunc("POST /v1/projects/{ref}/approve", a(h.decideProposal(true)))
	mux.HandleFunc("POST /v1/projects/{ref}/reject", a(h.decideProposal(false)))
	mux.HandleFunc("POST /v1/projects/{ref}/responsibilities", a(h.changeResponsibility))
	mux.HandleFunc("POST /v1/projects/{ref}/freeze", a(h.freeze))
	mux.HandleFunc("POST /v1/projects/{ref}/change-requests", a(h.requestChange))
	mux.HandleFunc("GET /v1/projects/{ref}/members", a(h.listMembers))
	mux.HandleFunc("POST /v1/projects/{ref}/members", a(h.addMember))
	mux.HandleFunc("DELETE /v1/projects/{ref}/members/{id}", a(h.removeMember))
	mux.HandleFunc("GET /v1/projects/{ref}/departments", a(h.listDepartments))
	mux.HandleFunc("POST /v1/projects/{ref}/departments", a(h.joinDepartment))
	mux.HandleFunc("POST /v1/projects/{ref}/departments/{department_id}/leave", a(h.leaveDepartment))
	mux.HandleFunc("GET /v1/projects/{ref}/budgets", a(h.budgets))
	mux.HandleFunc("POST /v1/projects/{ref}/budget-change-requests", a(h.requestBudgetChange))
	mux.HandleFunc("GET /v1/projects/{ref}/cost-allocations", a(h.costAllocations))
	mux.HandleFunc("POST /v1/projects/{ref}/cost-allocation-requests", a(h.requestCostAllocation))
	mux.HandleFunc("GET /v1/projects/{ref}/closure-checklist", a(h.closureChecklist))
	mux.HandleFunc("GET /v1/projects/{ref}/lineage", a(h.lineage))
	mux.HandleFunc("GET /v1/projects/{ref}/history", a(h.history))
	mux.HandleFunc("GET /v1/projects/{ref}/history/at", a(h.historyAt))
	mux.HandleFunc("GET /v1/projects/{ref}/integrity", a(h.integrity))
	mux.HandleFunc("POST /v1/projects/{ref}/{action}", a(h.lifecycle)) // submit, activate, suspend, ...
	mux.HandleFunc("GET /v1/projects/{ref}/resource-requests", a(h.listResourceRequests))
	mux.HandleFunc("POST /v1/projects/{ref}/resource-requests", a(h.createResourceRequest))
	mux.HandleFunc("GET /v1/projects/{ref}/resource-requests/{id}", a(h.getResourceRequest))
	mux.HandleFunc("GET /v1/projects/{ref}/resources", a(h.listResources))
	mux.HandleFunc("POST /v1/projects/{ref}/resource-conflicts/{rms_resource_id}/resolve", a(h.resolveResourceConflict))
	mux.HandleFunc("GET /v1/events/{id}", a(h.event))
	mux.HandleFunc("GET /v1/approvals", a(h.listApprovals))
	mux.HandleFunc("GET /v1/approvals/{id}", a(h.getApproval))
	mux.HandleFunc("POST /v1/approvals/{id}/decision", a(h.decide))
	mux.HandleFunc("POST /v1/approvals/{id}/cancel", a(h.cancelApproval))
	mux.HandleFunc("GET /v1/roles", a(h.roles))
	mux.HandleFunc("GET /v1/admin/approval-policies", a(h.listPolicies))
	mux.HandleFunc("GET /v1/admin/approval-policies/{kind}", a(h.getPolicy))
	mux.HandleFunc("PUT /v1/admin/approval-policies/{kind}", a(h.setPolicy))
	mux.HandleFunc("POST /v1/admin/roles", a(h.createRole))
	mux.HandleFunc("PUT /v1/admin/roles/{key}", a(h.updateRole))
	mux.HandleFunc("DELETE /v1/admin/roles/{key}", a(h.deleteRole))
	mux.HandleFunc("GET /v1/admin/organizations/{org_id}/owner", a(h.getOwner))
	mux.HandleFunc("PUT /v1/admin/organizations/{org_id}/owner", a(h.setOwner))
	mux.HandleFunc("DELETE /v1/admin/organizations/{org_id}/owner", a(h.clearOwner))
	mux.HandleFunc("GET /v1/admin/classifications", a(h.listCatalog(papp.ClassificationCatalog)))
	mux.HandleFunc("POST /v1/admin/classifications", a(h.createCatalog(papp.ClassificationCatalog)))
	mux.HandleFunc("PUT /v1/admin/classifications/{key}", a(h.updateCatalog(papp.ClassificationCatalog)))
	mux.HandleFunc("GET /v1/admin/project-types", a(h.listCatalog(papp.ProjectTypeCatalog)))
	mux.HandleFunc("POST /v1/admin/project-types", a(h.createCatalog(papp.ProjectTypeCatalog)))
	mux.HandleFunc("PUT /v1/admin/project-types/{key}", a(h.updateCatalog(papp.ProjectTypeCatalog)))
	mux.HandleFunc("GET /v1/directory/organizations", a(h.orgs))
	mux.HandleFunc("GET /v1/directory/organizations/{id}/departments", a(h.depts))
	mux.HandleFunc("GET /v1/directory/users", a(h.users))
	mux.HandleFunc("GET /v1/directory/users/{id}", a(h.user))
	mux.HandleFunc("GET /v1/admin/operations", a(h.operations))
	mux.HandleFunc("GET /v1/admin/directory/source", a(h.directorySource))
	mux.HandleFunc("PUT /v1/admin/directory/source", a(h.setDirectorySource))
	mux.HandleFunc("POST /v1/admin/directory/sync", a(h.requestDirectorySync))
	mux.HandleFunc("GET /v1/admin/directory/sync-runs", a(h.directorySyncRuns))
	mux.HandleFunc("GET /v1/admin/directory/organizations", a(h.localOrganizations))
	mux.HandleFunc("POST /v1/admin/directory/organizations", a(h.createLocalOrganization))
	mux.HandleFunc("PUT /v1/admin/directory/organizations/{id}", a(h.updateLocalOrganization))
	mux.HandleFunc("GET /v1/admin/directory/departments", a(h.localDepartments))
	mux.HandleFunc("POST /v1/admin/directory/departments", a(h.createLocalDepartment))
	mux.HandleFunc("PUT /v1/admin/directory/departments/{id}", a(h.updateLocalDepartment))
	mux.HandleFunc("GET /v1/admin/directory/users", a(h.localUsers))
	mux.HandleFunc("POST /v1/admin/directory/users", a(h.createLocalUser))
	mux.HandleFunc("PUT /v1/admin/directory/users/{id}", a(h.updateLocalUser))
	mux.HandleFunc("GET /v1/integrations/health", a(h.integrationHealth))
}

func (h *Handlers) me(w http.ResponseWriter, _ *http.Request, sub identity.Subject) error {
	writeJSON(w, 200, map[string]any{"user_id": sub.UserID, "username": sub.Username, "relationship": sub.Relationship,
		"organization_id": sub.OrgID, "department_id": sub.DepartmentID, "active": sub.Active, "platform_roles": sub.PlatformRoles})
	return nil
}

// ifMatch returns the version a governed write was based on; what names the record ("project",
// "membership", "participation", "approval"). It is required: version 0 would skip the service's version
// check, so it is refused like any malformed value.
func ifMatch(r *http.Request, what string) (int64, error) {
	v := r.Header.Get("If-Match")
	if v == "" {
		return 0, kernel.Errf(kernel.CodePreconditionRequired, "If-Match with the %s version is required", what)
	}
	n, err := strconv.ParseInt(trimQuotes(v), 10, 64)
	if err != nil || n < 1 {
		return 0, kernel.Errf(kernel.CodeValidation, "If-Match must be the %s version", what)
	}
	return n, nil
}

func trimQuotes(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func writeProject(w http.ResponseWriter, status int, v papp.View) {
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(v.Version, 10)))
	writeJSON(w, status, v)
}

func (h *Handlers) listProjects(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	page, err := h.Projects.List(r.Context(), sub, papp.ListFilter{Status: q.Get("status"), OwnerOrgID: q.Get("owner_organization_id"),
		DepartmentID: q.Get("department_id"), Classification: q.Get("classification"), Query: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit})
	if err != nil {
		return err
	}
	writeJSON(w, 200, page)
	return nil
}

type createProjectReq struct {
	Code                string `json:"code"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Objective           string `json:"objective"`
	Justification       string `json:"justification"`
	Type                string `json:"type"`
	Classification      string `json:"classification"`
	OwnerOrganizationID string `json:"owner_organization_id"`
	PrimaryDepartmentID string `json:"primary_department_id"`
	SponsorID           string `json:"sponsor_id"`
	ManagerID           string `json:"manager_id"`
	TechnicalLeadID     string `json:"technical_lead_id"`
	ProposalRef         string `json:"proposal_ref"`
	OriginalBudgetMinor *int64 `json:"original_budget_minor"`
	BudgetCurrency      string `json:"budget_currency"`
	SourceSystem        string `json:"source_system"`
	SourceRequestID     string `json:"source_request_id"`
}

func (h *Handlers) createProject(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b createProjectReq
	if err := decode(r, &b); err != nil {
		return err
	}
	v, err := h.Projects.Create(r.Context(), sub, papp.CreateInput{Code: b.Code, Name: b.Name, Description: b.Description,
		Objective: b.Objective, Justification: b.Justification, Type: b.Type, Classification: b.Classification,
		OwnerOrgID: kernel.ExternalRef(b.OwnerOrganizationID), PrimaryDeptID: kernel.ExternalRef(b.PrimaryDepartmentID),
		SponsorID: kernel.ExternalRef(b.SponsorID), ManagerID: kernel.ExternalRef(b.ManagerID),
		TechLeadID: kernel.ExternalRef(b.TechnicalLeadID), ProposalRef: b.ProposalRef, OriginalBudgetMinor: b.OriginalBudgetMinor,
		BudgetCurrency: b.BudgetCurrency, SourceSystem: b.SourceSystem, SourceRequestID: b.SourceRequestID})
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/projects/"+v.ID.String())
	writeProject(w, 201, v)
	return nil
}

func (h *Handlers) getProject(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	v, err := h.Projects.Get(r.Context(), sub, r.PathValue("ref"))
	if err != nil {
		return err
	}
	writeProject(w, 200, v)
	return nil
}

func (h *Handlers) updateProject(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "project")
	if err != nil {
		return err
	}
	var b struct {
		Name, Description, Objective, Type *string
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	v, err := h.Projects.UpdateDetails(r.Context(), sub, r.PathValue("ref"), ver,
		pdomain.DetailsInput{Name: b.Name, Description: b.Description, Objective: b.Objective, Type: b.Type})
	if err != nil {
		return err
	}
	writeProject(w, 200, v)
	return nil
}

type reasonReq struct {
	Reason string `json:"reason"`
}

func optionalReason(r *http.Request) (string, error) {
	if r.ContentLength == 0 {
		return "", nil
	}
	var b reasonReq
	return b.Reason, decode(r, &b)
}

func (h *Handlers) lifecycle(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	a, ok := pdomain.ParseAction(r.PathValue("action"))
	if !ok {
		return kernel.Errf(kernel.CodeNotFound, "unknown action %q", r.PathValue("action"))
	}
	ver, err := ifMatch(r, "project")
	if err != nil {
		return err
	}
	reason, err := optionalReason(r)
	if err != nil {
		return err
	}
	v, err := h.Projects.Transition(r.Context(), sub, r.PathValue("ref"), ver, a, reason)
	if err != nil {
		return err
	}
	writeProject(w, 200, v)
	return nil
}

// decideProposal decides the pending project.approval of a submitted proposal.
func (h *Handlers) decideProposal(approve bool) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
		ver, err := ifMatch(r, "project")
		if err != nil {
			return err
		}
		reason, err := optionalReason(r)
		if err != nil {
			return err
		}
		ctx := r.Context()
		// Visibility first (404), read outside the unit of work with no locks (SEC-38). The decision locks the project
		// row before the approval (LIN-11). The version is checked in the decision transaction (SEC-43).
		p, err := h.Projects.Get(kernel.OutsideUnitOfWork(ctx), sub, r.PathValue("ref"))
		if err != nil {
			return err
		}
		if _, err := h.Governance.DecideProposal(ctx, sub, p.ID, ver, approve, reason); err != nil {
			return err
		}
		v, err := h.Projects.Get(ctx, sub, p.ID.String())
		if err != nil {
			return err
		}
		writeProject(w, 200, v)
		return nil
	}
}

func (h *Handlers) changeResponsibility(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "project")
	if err != nil {
		return err
	}
	var b struct {
		Responsibility string `json:"responsibility"`
		UserID         string `json:"user_id"`
		Reason         string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	v, err := h.Projects.ChangeResponsibility(r.Context(), sub, r.PathValue("ref"), ver,
		pdomain.Responsibility(b.Responsibility), kernel.ExternalRef(b.UserID), b.Reason)
	if err != nil {
		return err
	}
	writeProject(w, 200, v)
	return nil
}

func (h *Handlers) freeze(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "project")
	if err != nil {
		return err
	}
	var b reasonReq
	if err := decode(r, &b); err != nil {
		return err
	}
	v, err := h.Projects.Freeze(r.Context(), sub, r.PathValue("ref"), ver, b.Reason)
	if err != nil {
		return err
	}
	writeProject(w, 200, v)
	return nil
}

func (h *Handlers) requestChange(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		Kind    string         `json:"kind"`
		Payload map[string]any `json:"payload"`
		Reason  string         `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	a, err := h.Projects.RequestChange(r.Context(), sub, r.PathValue("ref"), gdomain.Kind(b.Kind), b.Payload, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 201, a)
	return nil
}

// projectID resolves a project reference the caller can read.
// projectID resolves the path project before the handler writes. It reads outside the request's unit of work, so
// a keyed request takes the same locks as a plain one (SEC-38).
func (h *Handlers) projectID(r *http.Request, sub identity.Subject) (kernel.ID, error) {
	v, err := h.Projects.Get(kernel.OutsideUnitOfWork(r.Context()), sub, r.PathValue("ref"))
	return v.ID, err
}

func parseTime(s, name string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, kernel.Errf(kernel.CodeValidation, "%s must be an RFC 3339 timestamp", name)
	}
	t = t.UTC()
	return &t, nil
}

func (h *Handlers) listMembers(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	at, err := parseTime(r.URL.Query().Get("at"), "at")
	if err != nil {
		return err
	}
	ms, err := h.Members.List(r.Context(), sub, id, at, r.URL.Query().Get("include_ended") == "true")
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": ms})
	return nil
}

func (h *Handlers) addMember(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		UserID        string `json:"user_id"`
		Role          string `json:"role"`
		ValidFrom     string `json:"valid_from"`
		ValidUntil    string `json:"valid_until"`
		SponsorID     string `json:"sponsor_id"`
		Justification string `json:"justification"`
		Reason        string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	from, err := parseTime(b.ValidFrom, "valid_from")
	if err != nil {
		return err
	}
	until, err := parseTime(b.ValidUntil, "valid_until")
	if err != nil {
		return err
	}
	res, err := h.Members.Add(r.Context(), sub, id, mapp.AddInput{UserID: kernel.ExternalRef(b.UserID), Role: b.Role,
		ValidFrom: from, ValidUntil: until, SponsorID: kernel.ExternalRef(b.SponsorID), Justification: b.Justification}, b.Reason)
	if err != nil {
		return err
	}
	status := 201
	if res.Approval != nil {
		status = 202 // accepted: waits for an approval
	}
	writeJSON(w, status, res)
	return nil
}

func (h *Handlers) removeMember(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	pid, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	mid, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return err
	}
	ver, err := ifMatch(r, "membership")
	if err != nil {
		return err
	}
	ms, err := h.Members.Remove(r.Context(), sub, pid, mid, ver, r.URL.Query().Get("reason"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, ms)
	return nil
}

func (h *Handlers) listDepartments(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	at, err := parseTime(r.URL.Query().Get("at"), "at")
	if err != nil {
		return err
	}
	ps, err := h.Department.List(r.Context(), sub, id, at)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": ps})
	return nil
}

func (h *Handlers) joinDepartment(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	var b struct {
		DepartmentID string `json:"department_id"`
		Purpose      string `json:"purpose"`
		ValidFrom    string `json:"valid_from"`
		ValidUntil   string `json:"valid_until"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	from, err := parseTime(b.ValidFrom, "valid_from")
	if err != nil {
		return err
	}
	until, err := parseTime(b.ValidUntil, "valid_until")
	if err != nil {
		return err
	}
	res, err := h.Department.Join(r.Context(), sub, id, ptapp.JoinInput{DepartmentID: kernel.ExternalRef(b.DepartmentID),
		Purpose: b.Purpose, ValidFrom: from, ValidUntil: until})
	if err != nil {
		return err
	}
	status := 201
	if res.Approval != nil {
		status = 202 // accepted: a cross-organization join waits for an approval
	}
	writeJSON(w, status, res)
	return nil
}

func (h *Handlers) leaveDepartment(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "participation")
	if err != nil {
		return err
	}
	var b reasonReq
	if err := decode(r, &b); err != nil {
		return err
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	p, err := h.Department.Leave(r.Context(), sub, id, kernel.ExternalRef(r.PathValue("department_id")), ver, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (h *Handlers) closureChecklist(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	c, err := h.Projects.ClosureChecklist(r.Context(), sub, r.PathValue("ref"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, c)
	return nil
}

// lineage returns the ancestors and descendants of a project (spec section 12). depth defaults to 3 and is capped.
func (h *Handlers) lineage(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	depth := 0
	if q := r.URL.Query().Get("depth"); q != "" {
		d, err := strconv.Atoi(q)
		if err != nil {
			return kernel.Errf(kernel.CodeValidation, "depth must be an integer")
		}
		depth = d
	}
	g, err := h.Projects.Lineage(r.Context(), sub, r.PathValue("ref"), depth)
	if err != nil {
		return err
	}
	writeJSON(w, 200, g)
	return nil
}

func (h *Handlers) history(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := h.Projects.History(r.Context(), sub, r.PathValue("ref"), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		return err
	}
	writeJSON(w, 200, page)
	return nil
}

func (h *Handlers) historyAt(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	at, err := parseTime(r.URL.Query().Get("timestamp"), "timestamp")
	if err != nil {
		return err
	}
	if at == nil {
		return kernel.Errf(kernel.CodeValidation, "timestamp is required")
	}
	st, err := h.Projects.StateAt(r.Context(), sub, r.PathValue("ref"), *at)
	if err != nil {
		return err
	}
	ms, err := h.Members.List(r.Context(), sub, st.ID, at, false)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"timestamp": at, "project": st, "members": ms})
	return nil
}

func (h *Handlers) integrity(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if !sub.Active || (!sub.HasRole(identity.RoleAuditor) && !sub.HasRole(identity.RolePlatformAdmin)) {
		return kernel.Errf(kernel.CodeForbidden, "integrity checks are for active auditors and administrators")
	}
	id, err := h.projectID(r, sub)
	if err != nil {
		return err
	}
	broken, n, err := h.Chain.VerifyChain(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"events_checked": n, "intact": broken == nil, "first_broken_event": broken})
	return nil
}

func (h *Handlers) event(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return kernel.Errf(kernel.CodeNotFound, "event not found")
	}
	ev, err := h.Projects.Event(r.Context(), sub, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ev)
	return nil
}

func (h *Handlers) listApprovals(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	q := r.URL.Query()
	f := gapp.ListFilter{Status: q.Get("status")}
	// The cursor is opaque (SEC-33): it is opened here and sealed again below, so no approval id leaves in clear.
	cursor, err := h.Cursors.Open(q.Get("cursor"))
	if err != nil {
		return err
	}
	f.Cursor = cursor
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if ref := q.Get("project"); ref != "" {
		// Governance decides whether the caller may see the project's approvals (SEC-3).
		id, err := h.Projects.ResolveID(r.Context(), ref)
		if err != nil {
			return err
		}
		f.ProjectID = &id
	}
	page, err := h.Governance.List(r.Context(), sub, f)
	if err != nil {
		return err
	}
	if page.NextCursor != "" {
		page.NextCursor = h.Cursors.Seal(page.NextCursor)
	}
	writeJSON(w, 200, page)
	return nil
}

func (h *Handlers) getApproval(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return kernel.Errf(kernel.CodeNotFound, "approval not found")
	}
	a, err := h.Governance.Get(r.Context(), sub, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "approval")
	if err != nil {
		return err
	}
	var b struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	if b.Decision != "approve" && b.Decision != "reject" {
		return kernel.Errf(kernel.CodeValidation, "decision must be approve or reject")
	}
	id, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return kernel.Errf(kernel.CodeNotFound, "approval not found")
	}
	a, err := h.Governance.Decide(r.Context(), sub, id, ver, b.Decision == "approve", b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (h *Handlers) cancelApproval(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	ver, err := ifMatch(r, "approval")
	if err != nil {
		return err
	}
	reason, err := optionalReason(r)
	if err != nil {
		return err
	}
	id, err := kernel.ParseID(r.PathValue("id"))
	if err != nil {
		return kernel.Errf(kernel.CodeNotFound, "approval not found")
	}
	a, err := h.Governance.Cancel(r.Context(), sub, id, ver, reason)
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (h *Handlers) roles(w http.ResponseWriter, r *http.Request, _ identity.Subject) error {
	roles, err := h.Members.Roles(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, roles)
	return nil
}

// orgs lists the organizations the caller may see: every one for an INTERNAL subject, otherwise only their own (SEC-18).
func (h *Handlers) orgs(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	o, err := h.Directory.Organizations(r.Context())
	if err != nil {
		return err
	}
	if sub.Relationship != identity.Internal {
		o = slices.DeleteFunc(o, func(x organization.Organization) bool { return x.ID != sub.OrgID })
	}
	writeJSON(w, 200, map[string]any{"items": o})
	return nil
}

// depts lists the departments of an organization the caller may see. Another organization is not found, the same
// answer as an unknown one, so a non-INTERNAL subject cannot probe the directory (SEC-18).
func (h *Handlers) depts(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	orgID := kernel.ExternalRef(r.PathValue("id"))
	if sub.Relationship != identity.Internal && orgID != sub.OrgID {
		return kernel.Errf(kernel.CodeNotFound, "organization not found")
	}
	d, err := h.Directory.Departments(r.Context(), orgID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": d})
	return nil
}

// userSearchLimit caps the people one search returns (SEC-18).
const userSearchLimit = 20

func (h *Handlers) users(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if sub.Relationship != identity.Internal {
		return kernel.Errf(kernel.CodeForbidden, "directory search is for internal users")
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) < 3 {
		return kernel.Errf(kernel.CodeValidation, "q needs at least 3 characters")
	}
	orgID := kernel.ExternalRef(strings.TrimSpace(r.URL.Query().Get("organization_id")))
	u, err := h.Directory.SearchUsers(r.Context(), q, orgID, userSearchLimit)
	if err != nil {
		return err
	}
	// The query text is not logged: it is a name fragment. Lengths and counts show how the search is used.
	h.Log.InfoContext(r.Context(), "directory search", "actor", sub.UserID, "query_length", utf8.RuneCountInString(q),
		"results", len(u), "organization_filter", orgID != "", "correlation_id", kernel.CorrelationID(r.Context()))
	writeJSON(w, 200, map[string]any{"items": u})
	return nil
}

// user returns one directory user by Talaan ID. The rule is the search rule (SEC-18): internal callers only, and
// no email address exists in the User type. An unknown ID is 404 from the directory.
func (h *Handlers) user(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	if sub.Relationship != identity.Internal {
		return kernel.Errf(kernel.CodeForbidden, "directory search is for internal users")
	}
	u, err := h.Directory.User(r.Context(), kernel.ExternalRef(r.PathValue("id")))
	if err != nil {
		return err
	}
	writeJSON(w, 200, u)
	return nil
}

// operations returns the operations counts. It is live state, so it is never cached.
func (h *Handlers) operations(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	v, err := h.Ops.Summary(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

// directorySource returns the stored directory source, without the password. Administrators and auditors.
func (h *Handlers) directorySource(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	v, err := h.DirectorySource.Get(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

// setDirectorySource replaces the directory source. Administrators only; a reason is required. bind_password is
// write-only: omitted keeps the stored one, and no response carries it.
func (h *Handlers) setDirectorySource(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	var b struct {
		Mode         string  `json:"mode"`
		URL          string  `json:"url"`
		BindDN       string  `json:"bind_dn"`
		BaseDN       string  `json:"base_dn"`
		CAPEM        string  `json:"ca_pem"`
		BindPassword *string `json:"bind_password"`
		Reason       string  `json:"reason"`
	}
	if err := decode(r, &b); err != nil {
		return err
	}
	in := oapp.SourceInput{Mode: b.Mode, URL: b.URL, BindDN: b.BindDN, BaseDN: b.BaseDN, CAPEM: b.CAPEM, BindPassword: b.BindPassword}
	v, err := h.DirectorySource.Set(r.Context(), sub, in, b.Reason)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

// requestDirectorySync asks the worker for a directory sync now. Administrators only; no reason is required.
func (h *Handlers) requestDirectorySync(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	id, err := h.DirectorySync.Request(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "status": oapp.StatusRequested})
	return nil
}

// directorySyncRuns returns the latest directory sync runs, codes only. Administrators and auditors.
func (h *Handlers) directorySyncRuns(w http.ResponseWriter, r *http.Request, sub identity.Subject) error {
	w.Header().Set("Cache-Control", "no-store")
	runs, err := h.DirectorySync.Runs(r.Context(), sub)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": runs})
	return nil
}

func (h *Handlers) integrationHealth(w http.ResponseWriter, r *http.Request, _ identity.Subject) error {
	out := map[string]any{}
	ok := true
	for name, check := range h.Integration {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		if err := check(ctx); err != nil {
			out[name] = map[string]any{"status": "unavailable", "error": err.Error()}
			ok = false
		} else {
			out[name] = map[string]any{"status": "ok"}
		}
		cancel()
	}
	status := 200
	if !ok {
		status = 503
	}
	writeJSON(w, status, out)
	return nil
}
