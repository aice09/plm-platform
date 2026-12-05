package tests

import "testing"

// SEC-2: a responsibility (sponsor, manager, technical lead) confers its catalog role on the person named,
// so handing one over is a grant under the same ceiling and self-grant rules as a membership.
func TestResponsibilityHandoverFollowsTheGrantRules(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	id := newProject(e, alice)
	seedOwner(e, id, "dave")
	handover := func(tok, responsibility, user string) resp {
		return e.write(tok, "POST", "/v1/projects/"+id+"/responsibilities",
			map[string]any{"responsibility": responsibility, "user_id": "u-" + user, "reason": "handover"})
	}

	// an admin holds members.manage but not the manager's lifecycle or department rights
	e.must(e.do(carol, "POST", membersPath(id), grantBody("erin", "admin")), 201)
	wantForbidden(t, handover(e.token("erin", nil), "manager", "alice"), "you cannot grant role manager")

	// nobody hands a responsibility to themselves
	wantForbidden(t, handover(carol, "sponsor", "carol"), "yourself")

	// an owner may hand over a role whose permissions the owner holds
	e.must(handover(e.token("dave", nil), "manager", "erin"), 200)
}
