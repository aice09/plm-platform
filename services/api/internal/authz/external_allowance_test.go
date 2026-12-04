package authz

import (
	"testing"

	mdomain "github.com/aice09/plm-platform/services/api/internal/membership/domain"
)

func TestExternalRoleWithinAllowance(t *testing.T) {
	tests := []struct {
		name string
		role mdomain.Role
		want bool
	}{
		{"read-only external role", mdomain.Role{ExternalAllowed: true, Permissions: []string{"project.read", "resources.read"}}, true},
		{"not external-allowed", mdomain.Role{ExternalAllowed: false, Permissions: []string{"project.read"}}, false},
		{"permission beyond the allowance", mdomain.Role{ExternalAllowed: true, Permissions: []string{"project.read", "members.read"}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExternalRoleWithinAllowance(tc.role); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
