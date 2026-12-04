package domain

import "testing"

func TestEvaluate(t *testing.T) {
	ok := Facts{RoleWithinAllowance: true, UserActive: true, SponsorActiveInternal: true, GrantorCovered: true}
	tests := []struct {
		name string
		f    Facts
		want string // "" = keep
	}{
		{"compliant grant stands", ok, ""},
		{"role leaves the external allowance", with(ok, func(f *Facts) { f.RoleWithinAllowance = false }), RuleRoleAllowance},
		{"RESTRICTED project", with(ok, func(f *Facts) { f.ProjectRestricted = true }), RuleRestricted},
		{"grantee inactive", with(ok, func(f *Facts) { f.UserActive = false }), RuleUserInactive},
		{"sponsor not active internal", with(ok, func(f *Facts) { f.SponsorActiveInternal = false }), RuleSponsor},
		{"grantor no longer covered", with(ok, func(f *Facts) { f.GrantorCovered = false }), RuleGrantCeiling},
		// the first failing rule is the one reported
		{"role rule wins over RESTRICTED", Facts{ProjectRestricted: true, UserActive: true, SponsorActiveInternal: true,
			GrantorCovered: true}, RuleRoleAllowance},
		{"RESTRICTED wins over grantee", Facts{RoleWithinAllowance: true, ProjectRestricted: true, SponsorActiveInternal: true,
			GrantorCovered: true}, RuleRestricted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := Evaluate(tc.f)
			if (tc.want != "") != v.Revoke || v.Rule != tc.want {
				t.Fatalf("got %+v, want rule %q", v, tc.want)
			}
		})
	}
}

func with(f Facts, change func(*Facts)) Facts {
	change(&f)
	return f
}
