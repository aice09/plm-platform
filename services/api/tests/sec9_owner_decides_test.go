package tests

import (
	"strings"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// SEC-9 (ADR-0020): the active owner of the joining department's organization decides a
// participation.cross_org approval. Without an owner a join is refused (403); an owner who requested or
// initiated the join cannot decide it (409). At decision time only the current owner may decide.

// crossOrgUser adds an active INTERNAL member of org-b to the directory.
func crossOrgUser(e *env, name string) {
	e.dir.Users[kernel.ExternalRef("u-"+name)] = organization.User{ID: kernel.ExternalRef("u-" + name), Username: name,
		DisplayName: name, OrgID: "org-b", DepartmentID: "dept-b1", Relationship: "INTERNAL", Active: true}
}

// setOwner records user as the owner of org through the administrator endpoint.
func setOwner(e *env, org, user string) {
	e.must(e.do(e.token("bob", []string{"plm-admin"}), "PUT", "/v1/admin/organizations/"+org+"/owner",
		map[string]any{"user_id": "u-" + user, "reason": "steward"}), 200)
}

// setUpOrgBOwner records olga, a plm-approver of org-b, as the owner of org-b and returns her token.
func setUpOrgBOwner(e *env) string {
	crossOrgUser(e, "olga")
	setOwner(e, "org-b", "olga")
	return e.token("olga", []string{"plm-approver"})
}

// createProjectWith opens a project as initiator, managed by manager (who holds departments.manage).
func createProjectWith(e *env, initiator, manager string) string {
	r := e.must(e.do(e.token(initiator, nil), "POST", "/v1/projects", map[string]any{"name": "Atlas", "objective": "map things",
		"justification": "needed", "classification": "INTERNAL", "owner_organization_id": "org-a",
		"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-" + manager}), 201)
	return r.body["id"].(string)
}

// Request time: a cross-organization join needs an owner who can decide it; a same-organization join does not.
func TestCrossOrgJoinNeedsReceivingOwner(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := createProjectWith(e, "alice", "carol")
	joinPath := "/v1/projects/" + id + "/departments"

	// org-b has no owner: refused with 403 and a message that says so
	r := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 403)
	if !strings.Contains(errMessage(r), "has no owner") {
		t.Fatalf("message must say the organization has no owner: %q", errMessage(r))
	}

	// same-organization join is unchanged: org-a has no owner and joins at once
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "build"}), 201)

	// with an owner recorded, the cross-organization join waits for approval
	setUpOrgBOwner(e)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202)
}

// Request time: an owner who requested the join, or who initiated the project, cannot decide it (409).
func TestCrossOrgJoinRefusedWhenOwnerIsAParty(t *testing.T) {
	e := setup(t)

	// the owner is the requester (manager of the project)
	crossOrgUser(e, "mara")
	setOwner(e, "org-b", "mara")
	mara := e.token("mara", nil)
	idRequester := createProjectWith(e, "alice", "mara")
	e.must(e.do(mara, "POST", "/v1/projects/"+idRequester+"/departments", map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 409)

	// the owner is the initiator of the project
	crossOrgUser(e, "dora")
	setOwner(e, "org-b", "dora")
	idInitiator := createProjectWith(e, "dora", "carol")
	e.must(e.do(e.token("carol", nil), "POST", "/v1/projects/"+idInitiator+"/departments", map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 409)
}

// Decision time: a non-owner with the step role is refused (403); the current owner decides and the department joins.
func TestCrossOrgOnlyTheReceivingOwnerDecides(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	olga := setUpOrgBOwner(e)
	id := createProjectWith(e, "alice", "carol")
	joinPath := "/v1/projects/" + id + "/departments"

	aid := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202).body["approval"].(map[string]any)["id"].(string)
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "reject", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	if st := e.must(e.do(carol, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("a refused decision must leave the approval pending: %v", st)
	}

	e.must(e.do(olga, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)
	list := e.must(e.do(carol, "GET", joinPath, nil), 200).body["items"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["department_id"] != "dept-b1" {
		t.Fatalf("the owner's approval must join the department: %v", list)
	}
}

// Decision time: the owner is re-checked against the requester and the initiator (409) while the approval is pending.
func TestCrossOrgDecisionRechecksSeparationOfDuties(t *testing.T) {
	e := setup(t)
	approver := e.token("approver", []string{"plm-approver"})
	olga := setUpOrgBOwner(e)
	crossOrgUser(e, "mara")
	crossOrgUser(e, "dora")

	// the requester becomes the owner after the request
	idA := createProjectWith(e, "alice", "mara")
	aid := e.must(e.do(e.token("mara", nil), "POST", "/v1/projects/"+idA+"/departments", map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202).body["approval"].(map[string]any)["id"].(string)
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	setOwner(e, "org-b", "mara")
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 409)

	// the initiator becomes the owner after the request
	idB := createProjectWith(e, "dora", "carol")
	bid := e.must(e.do(e.token("carol", nil), "POST", "/v1/projects/"+idB+"/departments", map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202).body["approval"].(map[string]any)["id"].(string)
	setOwner(e, "org-b", "dora")
	e.must(e.do(approver, "POST", "/v1/approvals/"+bid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(bid)), 409)

	// the owner check is not a bypass: nobody but a non-party owner decides, and the old owner is gone
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("refused decisions must leave the approval pending: %v", st)
	}
	e.must(e.do(olga, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
}

// A pending approval created before the owner changed is decided only by the current owner.
func TestCrossOrgPendingApprovalFollowsTheCurrentOwner(t *testing.T) {
	e := setup(t)
	olga := setUpOrgBOwner(e)
	crossOrgUser(e, "pia")
	pia := e.token("pia", []string{"plm-approver"})
	carol := e.token("carol", nil)
	id := createProjectWith(e, "alice", "carol")
	joinPath := "/v1/projects/" + id + "/departments"

	aid := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202).body["approval"].(map[string]any)["id"].(string)
	setOwner(e, "org-b", "pia")
	e.must(e.do(olga, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	e.must(e.do(pia, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)
	if n := len(e.must(e.do(carol, "GET", joinPath, nil), 200).body["items"].([]any)); n != 1 {
		t.Fatalf("the current owner's approval must join the department: %d", n)
	}
}

// An owner who is inactive, or removed, counts as no owner: requests are refused and pending decisions too.
func TestCrossOrgInactiveOwnerCountsAsNone(t *testing.T) {
	e := setup(t)
	olga := setUpOrgBOwner(e)
	approver := e.token("approver", []string{"plm-approver"})
	carol := e.token("carol", nil)
	id := createProjectWith(e, "alice", "carol")
	joinPath := "/v1/projects/" + id + "/departments"
	e.dir.PutDepartment(organization.Department{ID: "dept-b3", OrgID: "org-b", Name: "Pilot", Active: true})

	aid := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202).body["approval"].(map[string]any)["id"].(string)

	olgaUser := e.dir.Users["u-olga"]
	olgaUser.Active = false
	e.dir.Users["u-olga"] = olgaUser
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b3", "purpose": "pilot"}), 403)
	// an inactive owner has no role either, so the refusal comes from an active approver's decision
	if msg := errMessage(e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)); !strings.Contains(msg, "has no owner") {
		t.Fatalf("an inactive owner must be refused as no owner: %q", msg)
	}

	olgaUser.Active = true
	e.dir.Users["u-olga"] = olgaUser
	e.must(e.do(olga, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)

	// the owner is removed by an administrator: the same refusal
	bid := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b3", "purpose": "pilot"}), 202).body["approval"].(map[string]any)["id"].(string)
	e.must(e.do(e.token("bob", []string{"plm-admin"}), "DELETE", "/v1/admin/organizations/org-b/owner", map[string]any{"reason": "owner leaves"}), 204)
	if msg := errMessage(e.must(e.do(olga, "POST", "/v1/approvals/"+bid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(bid)), 403)); !strings.Contains(msg, "has no owner") {
		t.Fatalf("a removed owner must be refused as no owner: %q", msg)
	}
}
