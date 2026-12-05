package tests

import (
	"slices"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
)

// freeze in allowed_actions: offered exactly when the caller may freeze (authz.CanFreeze) and the state allows it.
func projectActions(r resp) []string {
	var out []string
	for _, a := range r.body["allowed_actions"].([]any) {
		out = append(out, a.(string))
	}
	return out
}

func TestFreezeIsOfferedToApprovers(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("carol", nil)) // carol is the manager, so she can read the project
	cases := []struct {
		name string
		tok  string
		want bool
	}{
		{"approver", e.token("carol", []string{"plm-approver"}), true},
		{"admin", e.token("carol", []string{"plm-admin"}), true},
		{"manager without the approver role", e.token("carol", nil), false},
		{"auditor", e.token("auditor", []string{"plm-auditor"}), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := e.must(e.do(c.tok, "GET", "/v1/projects/"+id, nil), 200)
			if got := slices.Contains(projectActions(r), "freeze"); got != c.want {
				t.Fatalf("freeze offered = %v, want %v: %v", got, c.want, projectActions(r))
			}
		})
	}
}

// An inactive account gets no permissions, so it cannot read the project; the predicate itself refuses it.
func TestFreezePredicateRefusesInactiveApprovers(t *testing.T) {
	inactive := identity.Subject{UserID: "u-approver", Active: false, PlatformRoles: []string{identity.RoleApprover}}
	if err := authz.CanFreeze(inactive); err == nil {
		t.Fatal("an inactive approver may not freeze")
	}
	active := inactive
	active.Active = true
	if err := authz.CanFreeze(active); err != nil {
		t.Fatalf("an active approver may freeze: %v", err)
	}
}

// A terminal project offers no freeze, even to an approver: the domain refuses a freeze there.
func TestFreezeNotOfferedOnTerminalProject(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("carol", nil))
	approver := e.token("carol", []string{"plm-approver"})
	e.must(e.write(approver, "POST", "/v1/projects/"+id+"/cancel", map[string]any{"reason": "no longer needed"}), 200)
	r := e.must(e.do(approver, "GET", "/v1/projects/"+id, nil), 200)
	if slices.Contains(projectActions(r), "freeze") {
		t.Fatalf("a cancelled project offers freeze: %v", projectActions(r))
	}
	e.must(e.write(approver, "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "dispute"}), 409)
}

func TestFreezeNotOfferedOnFrozenProject(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("carol", nil))
	approver := e.token("carol", []string{"plm-approver"})
	e.must(e.write(approver, "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "dispute"}), 200)
	r := e.must(e.do(approver, "GET", "/v1/projects/"+id, nil), 200)
	if slices.Contains(projectActions(r), "freeze") {
		t.Fatalf("a frozen project offers freeze again: %v", projectActions(r))
	}
}
