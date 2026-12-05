package tests

import (
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// SEC-36: the governed writes that have a version to compare require If-Match. A missing header is 428,
// a stale one 412. Creates (POST members, POST departments) and change-requests have no existing version
// and stay unconditional; see the openapi If-Match description.

func TestFreezeRequiresTheProjectVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	approver := e.token("approver", []string{"plm-approver"})
	path := "/v1/projects/" + id + "/freeze"

	e.must(e.do(approver, "POST", path, map[string]any{"reason": "audit"}), 428)
	e.must(e.do(approver, "POST", path, map[string]any{"reason": "audit"}, "If-Match", `"999"`), 412)
	e.must(e.write(approver, "POST", path, map[string]any{"reason": "audit"}), 200)
}

func TestProposalDecisionRequiresTheProjectVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	// carol manages the project (she can read it) and holds the approver role for the decision.
	approver := e.token("carol", []string{"plm-approver"})

	// The project has no pending proposal, so a correct version reaches the 409 that follows the check.
	for _, action := range []string{"approve", "reject"} {
		path := "/v1/projects/" + id + "/" + action
		e.must(e.do(approver, "POST", path, map[string]any{"reason": "ok"}), 428)
		e.must(e.do(approver, "POST", path, map[string]any{"reason": "ok"}, "If-Match", `"999"`), 412)
		e.must(e.write(approver, "POST", path, map[string]any{"reason": "ok"}), 409)
	}
}

func TestMemberRemovalRequiresTheMembershipVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	list := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/members", nil), 200)
	var membership string
	for _, m := range list.body["items"].([]any) {
		if mm := m.(map[string]any); mm["user_id"] == "u-erin" {
			membership = mm["id"].(string)
		}
	}
	if membership == "" {
		t.Fatal("erin has no membership")
	}
	path := "/v1/projects/" + id + "/members/" + membership + "?reason=rotated"

	if r := e.do(carol, "DELETE", path, nil); r.status != 428 || errCode(r) != "precondition_required" {
		t.Fatalf("without If-Match: want 428 precondition_required, got %d %s", r.status, errCode(r))
	}
	e.must(e.do(carol, "DELETE", path, nil, "If-Match", `"999"`), 412)
	e.must(e.do(carol, "DELETE", path, nil, "If-Match", e.membershipETag(membership)), 200)
}

func TestDepartmentLeaveRequiresTheParticipationVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	started := e.clock.Now().Format(time.RFC3339Nano)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/departments", map[string]any{"department_id": "dept-a2", "purpose": "ops", "valid_from": started}), 201)
	e.clock.Advance(time.Hour)    // a participation can only end after it started
	carol = e.token("carol", nil) // the advanced clock has moved past the first token's expiry
	path := "/v1/projects/" + id + "/departments/dept-a2/leave"

	if r := e.do(carol, "POST", path, map[string]any{"reason": "done"}); r.status != 428 || errCode(r) != "precondition_required" {
		t.Fatalf("without If-Match: want 428 precondition_required, got %d %s", r.status, errCode(r))
	}
	e.must(e.do(carol, "POST", path, map[string]any{"reason": "done"}, "If-Match", `"999"`), 412)
	e.must(e.do(carol, "POST", path, map[string]any{"reason": "done"}, "If-Match", e.participationETag(id, "dept-a2")), 200)
}

func TestCreatesTakeNoVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/departments", map[string]any{"department_id": "dept-a2", "purpose": "ops"}), 201)
	// change-requests create a pending approval; nothing that has a version is written.
	if r := e.do(carol, "POST", "/v1/projects/"+id+"/change-requests", map[string]any{"kind": "project.close", "reason": "done"}); r.status == 428 {
		t.Fatalf("change-requests must not require If-Match, got 428")
	}
}

// A platform role in the token is not enough: the directory account must be active.
func TestFreezeAndIntegrityRefuseInactiveAccounts(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("carol", nil))
	for _, name := range []string{"approver", "auditor"} {
		u := e.dir.Users[kernel.ExternalRef("u-"+name)]
		u.Active = false
		e.dir.Users[kernel.ExternalRef("u-"+name)] = u
	}
	e.must(e.write(e.token("approver", []string{"plm-approver"}), "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "audit"}), 403)
	e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 403)
}
