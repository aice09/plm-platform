// Package authz is the policy decision point for project-scoped actions:
// RBAC from project roles plus ABAC on subject, project state and
// classification (spec §4.3). It sits behind an interface-free struct so it
// can later be replaced by an OPA-backed implementation with the same method.
package authz

import (
	"context"
	"slices"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mdomain "github.com/aice09/plm-platform/services/api/internal/membership/domain"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

type Permission string

const (
	ProjectRead       Permission = "project.read"
	ProjectUpdate     Permission = "project.update"
	ProjectLifecycle  Permission = "project.lifecycle"
	MembersRead       Permission = "members.read"
	MembersManage     Permission = "members.manage"
	DepartmentsManage Permission = "departments.manage"
	HistoryRead       Permission = "history.read"
	HistoryExport     Permission = "history.export"
	FinanceRead       Permission = "finance.read"
	FinanceRequest    Permission = "finance.request"
	ResourcesRead     Permission = "resources.read"
	ResourcesRequest  Permission = "resources.request"
	GovernanceRequest Permission = "governance.request"
)

// AllPermissions is every permission a project role may carry; the role catalog validates against it.
var AllPermissions = []Permission{ProjectRead, ProjectUpdate, ProjectLifecycle, MembersRead, MembersManage,
	DepartmentsManage, HistoryRead, HistoryExport, FinanceRead, FinanceRequest, ResourcesRead, ResourcesRequest,
	GovernanceRequest}

// ExternalPermissions are the only permissions an external-allowed role may carry: external
// collaborators read the project and its resources, and never change or manage anything (threat model T-28).
var ExternalPermissions = []Permission{ProjectRead, ResourcesRead}

// readOnly permissions never change state and stay available on terminal projects.
var readOnly = map[Permission]bool{ProjectRead: true, MembersRead: true, HistoryRead: true,
	HistoryExport: true, FinanceRead: true, ResourcesRead: true}

// RoleOwner is the project role that may grant the owner role and holds every permission.
const RoleOwner = "owner"

// MembershipReader is the port the policy uses to read effective project roles.
type MembershipReader interface {
	RolesAt(ctx context.Context, projectID kernel.ID, userID kernel.ExternalRef, at time.Time) ([]string, error)
}

// RoleCatalog is the port to the configurable role definitions.
type RoleCatalog interface {
	Roles(ctx context.Context) (map[string]mdomain.Role, error)
}

type Authorizer struct {
	Members MembershipReader
	Catalog RoleCatalog
	Clock   kernel.Clock
}

// roleKeys returns the project role keys s holds on p: active memberships and direct responsibilities.
func (a *Authorizer) roleKeys(ctx context.Context, s identity.Subject, p pdomain.State) ([]string, error) {
	keys, err := a.Members.RolesAt(ctx, p.ID, s.UserID, a.Clock.Now())
	if err != nil {
		return nil, err
	}
	// Direct responsibilities on the project record carry the matching role.
	if s.UserID == p.SponsorID {
		keys = append(keys, "sponsor")
	}
	if s.UserID == p.ManagerID {
		keys = append(keys, "manager")
	}
	if s.UserID == p.TechLeadID {
		keys = append(keys, "technical_lead")
	}
	return keys, nil
}

// Permissions returns the effective permission set of s on project p.
func (a *Authorizer) Permissions(ctx context.Context, s identity.Subject, p pdomain.State) (map[Permission]bool, error) {
	out := map[Permission]bool{}
	if !s.Active || s.UserID == "" {
		return out, nil
	}
	if s.HasRole(identity.RoleAuditor) || s.HasRole(identity.RolePlatformAdmin) {
		for perm := range readOnly {
			out[perm] = true
		}
	}
	keys, err := a.roleKeys(ctx, s, p)
	if err != nil {
		return nil, err
	}
	catalog, err := a.Catalog.Roles(ctx)
	if err != nil {
		return nil, err
	}
	external := s.Relationship != identity.Internal
	for _, k := range keys {
		r, ok := catalog[k]
		if !ok || (external && !r.ExternalAllowed) {
			continue
		}
		for _, perm := range r.Permissions {
			out[Permission(perm)] = true
		}
	}
	// ABAC: external subjects never see RESTRICTED projects.
	if external && p.Classification == "RESTRICTED" {
		return map[Permission]bool{}, nil
	}
	// ABAC: terminal projects are read-only for everyone.
	if p.Status.Terminal() {
		for perm := range out {
			if !readOnly[perm] {
				delete(out, perm)
			}
		}
	}
	return out, nil
}

// Require returns a forbidden error unless s holds perm on p.
func (a *Authorizer) Require(ctx context.Context, s identity.Subject, perm Permission, p pdomain.State) error {
	perms, err := a.Permissions(ctx, s, p)
	if err != nil {
		return err
	}
	if !perms[perm] {
		return kernel.Errf(kernel.CodeForbidden, "%s is not allowed on project %s", perm, p.Code)
	}
	return nil
}

// CanGrant is the membership grant rule (threat model F-1, T-17). actor grants role to target on p. It runs when a
// membership is added, when a responsibility is handed over, and again when an approved external access executes,
// against the requester. The actor must hold members.manage, must not grant to themselves, may grant owner only
// while holding owner, and may grant only permissions the actor holds on p.
func (a *Authorizer) CanGrant(ctx context.Context, actor identity.Subject, target kernel.ExternalRef, role mdomain.Role, p pdomain.State) error {
	if target == actor.UserID {
		return kernel.Errf(kernel.CodeForbidden, "you cannot grant a role to yourself")
	}
	perms, err := a.Permissions(ctx, actor, p)
	if err != nil {
		return err
	}
	if !perms[MembersManage] {
		return kernel.Errf(kernel.CodeForbidden, "%s is not allowed on project %s", MembersManage, p.Code)
	}
	if role.Key == RoleOwner {
		keys, err := a.roleKeys(ctx, actor, p)
		if err != nil {
			return err
		}
		if !slices.Contains(keys, RoleOwner) {
			return kernel.Errf(kernel.CodeForbidden, "only a project owner can grant the %s role", RoleOwner)
		}
	}
	for _, perm := range role.Permissions {
		if !perms[Permission(perm)] {
			return kernel.Errf(kernel.CodeForbidden, "you cannot grant role %s: it carries %s, which you do not hold on this project", role.Key, perm)
		}
	}
	return nil
}

// ExternalRoleWithinAllowance reports whether role may still be held by an external subject: it is marked
// external-allowed and carries nothing beyond ExternalPermissions (SEC-13, SEC-28). Revalidation uses it to
// find grants whose role was changed after they were made.
func ExternalRoleWithinAllowance(role mdomain.Role) bool {
	if !role.ExternalAllowed {
		return false
	}
	allowed := map[string]bool{}
	for _, p := range ExternalPermissions {
		allowed[string(p)] = true
	}
	for _, p := range role.Permissions {
		if !allowed[p] {
			return false
		}
	}
	return true
}

// CanAdminister gates the administrative catalogs and policies (roles, classifications,
// project types, approval policies): platform administrators only.
func CanAdminister(s identity.Subject) error {
	if !s.Active || !s.HasRole(identity.RolePlatformAdmin) {
		return kernel.Errf(kernel.CodeForbidden, "administration requires the %s role", identity.RolePlatformAdmin)
	}
	return nil
}

// CanFreeze gates governance freezes: active approvers and platform administrators. The project service uses it
// for the freeze itself and for the freeze entry in allowed_actions, so both answer the same question.
func CanFreeze(s identity.Subject) error {
	if !s.Active || (!s.HasRole(identity.RoleApprover) && !s.HasRole(identity.RolePlatformAdmin)) {
		return kernel.Errf(kernel.CodeForbidden, "governance freezes are placed by active approvers")
	}
	return nil
}

// CanViewOperations gates the operations summary: active auditors and platform administrators.
func CanViewOperations(s identity.Subject) error {
	if !s.Active || (!s.HasRole(identity.RoleAuditor) && !s.HasRole(identity.RolePlatformAdmin)) {
		return kernel.Errf(kernel.CodeForbidden, "operations are for active auditors and administrators")
	}
	return nil
}

// CanCreateProject: only active internal people may initiate projects.
func CanCreateProject(s identity.Subject) error {
	if !s.Active || s.UserID == "" || s.Relationship != identity.Internal {
		return kernel.Errf(kernel.CodeForbidden, "only active internal users may initiate projects")
	}
	return nil
}

// CanDecideApproval is the decision rule for every governance step and project review (threat model T-23 to
// T-25). The decider must hold the step's platform role, be active and INTERNAL, and not be a party to the
// change (excluded: requester, initiator, subject). Platform decision roles need no project membership, so an
// external identity is refused here whatever its project roles are.
func CanDecideApproval(s identity.Subject, requiredPlatformRole string, excluded ...kernel.ExternalRef) error {
	if !s.Active || !s.HasRole(requiredPlatformRole) {
		return kernel.Errf(kernel.CodeForbidden, "approval requires the %s role", requiredPlatformRole)
	}
	if s.Relationship != identity.Internal {
		return kernel.Errf(kernel.CodeForbidden, "approval decisions are reserved for internal users")
	}
	for _, e := range excluded {
		if e != "" && e == s.UserID {
			return kernel.Errf(kernel.CodeForbidden, "separation of duties: you cannot approve a change you initiated, requested or are the subject of")
		}
	}
	return nil
}

// PlatformView reports whether s sees approvals through a platform role rather than project membership: an
// active INTERNAL approver, auditor or holder of the step's role. External identities never do.
func PlatformView(s identity.Subject, requiredRole string) bool {
	return s.Active && s.Relationship == identity.Internal &&
		(s.HasRole(identity.RoleApprover) || s.HasRole(identity.RoleAuditor) || s.HasRole(requiredRole))
}
