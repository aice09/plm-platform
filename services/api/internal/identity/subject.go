// Package identity defines the authenticated subject seen by the application
// layer. Token verification and identity mapping live in adapters.
package identity

import (
	"context"
	"slices"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Relationship is the identity relationship category (spec §4.1). It is
// context for authorization, never an authorization decision by itself.
type Relationship string

const (
	Internal   Relationship = "INTERNAL"
	External   Relationship = "EXTERNAL"
	Researcher Relationship = "RESEARCHER"
)

// Platform roles come from Keycloak realm roles; project roles come from PLM.
const (
	RolePlatformAdmin = "plm-admin"    // administration of catalogs and policies
	RoleApprover      = "plm-approver" // may decide governance approvals
	RoleAuditor       = "plm-auditor"  // read-only access to every project and its history
	RoleSecurity      = "plm-security" // a decider in approval policy steps
)

// KnownPlatformRoles is the allowlist of realm roles the API honours. Any other realm role is ignored,
// including a new plm-* role until it is added here.
var KnownPlatformRoles = []string{RolePlatformAdmin, RoleApprover, RoleAuditor, RoleSecurity}

// Subject is the caller, resolved to a stable Talaan identity.
type Subject struct {
	UserID        kernel.ExternalRef // Talaan entryUUID, never Keycloak's sub
	Issuer        string
	KeycloakSub   string
	Username      string
	Relationship  Relationship
	OrgID         kernel.ExternalRef // possibly stale context from the directory
	DepartmentID  kernel.ExternalRef
	Active        bool
	PlatformRoles []string
}

func (s Subject) HasRole(r string) bool { return slices.Contains(s.PlatformRoles, r) }

// Actor returns the event actor for this subject.
func (s Subject) Actor() kernel.Actor {
	return kernel.Actor{UserID: s.UserID, OrgID: s.OrgID, DepartmentID: s.DepartmentID}
}

type ctxKey struct{}

func WithSubject(ctx context.Context, s Subject) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// FromContext returns the subject; ok is false for unauthenticated contexts.
func FromContext(ctx context.Context) (Subject, bool) {
	s, ok := ctx.Value(ctxKey{}).(Subject)
	return s, ok
}
