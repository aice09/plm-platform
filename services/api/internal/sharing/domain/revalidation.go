// Package domain holds the rules that decide whether an external grant may stand (SHR-1). The rules are pure:
// the application layer gathers the facts from the directory, the catalog and the project, then asks here.
package domain

// The rule texts are stored as the removal reason of a revoked grant and shown in the journal.
const (
	RuleRoleAllowance = "SEC-13: the role is no longer external-allowed or carries permissions beyond the external allowance"
	RuleRestricted    = "RESTRICTED: external holders may not reach a RESTRICTED project"
	RuleUserInactive  = "spec 4.3: the subject is inactive or no longer in the directory"
	RuleSponsor       = "spec 4.4 and 11.5: the sponsor is no longer an active internal user"
	RuleGrantCeiling  = "SEC-2: the requester no longer holds the rights the grant needs"
)

// Facts are the answers to the revalidation questions for one external grant.
type Facts struct {
	RoleWithinAllowance   bool // authz.ExternalRoleWithinAllowance for the role as it is now
	ProjectRestricted     bool // the project is classified RESTRICTED
	UserActive            bool // the grantee is active in the directory
	SponsorActiveInternal bool // the named sponsor is an active INTERNAL user
	GrantorCovered        bool // the requester still holds members.manage and every permission of the role
}

// Verdict is the outcome for one grant. Rule is set when Revoke is true.
type Verdict struct {
	Revoke bool
	Rule   string
}

// Evaluate applies the rules in a fixed order and reports the first one that fails. An external grant that
// cannot be shown to satisfy every rule is revoked, not kept (safest option where the spec is silent).
func Evaluate(f Facts) Verdict {
	switch {
	case !f.RoleWithinAllowance:
		return Verdict{Revoke: true, Rule: RuleRoleAllowance}
	case f.ProjectRestricted:
		return Verdict{Revoke: true, Rule: RuleRestricted}
	case !f.UserActive:
		return Verdict{Revoke: true, Rule: RuleUserInactive}
	case !f.SponsorActiveInternal:
		return Verdict{Revoke: true, Rule: RuleSponsor}
	case !f.GrantorCovered:
		return Verdict{Revoke: true, Rule: RuleGrantCeiling}
	}
	return Verdict{}
}
