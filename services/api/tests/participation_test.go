package tests

import (
	"context"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// Acceptance 3: several participating departments, one primary department, dated
// participation, cross-organization approval, leaving as a dated event.
func TestDepartmentParticipation(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	id := newProject(e, alice)
	carol := e.token("carol", nil) // manager: departments.manage
	approver := setUpOrgBOwner(e)  // org-b's owner decides its cross-organization joins (SEC-9)
	e.dir.PutDepartment(organization.Department{ID: "dept-a3", OrgID: "org-a", Name: "QA", Active: true})
	e.dir.PutDepartment(organization.Department{ID: "dept-b2", OrgID: "org-b", Name: "Field", Active: true})
	joinPath := "/v1/projects/" + id + "/departments"

	// one primary department: it cannot also participate
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a1", "purpose": "x"}), 422)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2"}), 422) // purpose required
	past := e.clock.Now().Add(-time.Hour)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "x",
		"valid_from": past.Format(time.RFC3339Nano)}), 422)

	// several participating departments in the same organization join at once
	first := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "build the rover"}), 201)
	if first.body["participation"].(map[string]any)["organization_id"] != "org-a" {
		t.Fatalf("participation: %v", first.body)
	}
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a3", "purpose": "quality"}), 201)

	// no double participation in an overlapping period
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "again"}), 409)

	// cross-organization departments wait for approval; two requests may be pending together
	b1 := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab tests"}), 202)
	b2 := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b2", "purpose": "field tests"}), 202)
	b1Approval := b1.body["approval"].(map[string]any)
	b2Approval := b2.body["approval"].(map[string]any)
	if b1Approval["kind"] != "participation.cross_org" || b1.body["participation"] != nil {
		t.Fatalf("cross-org join must wait for an approval: %v", b1.body)
	}
	now := e.must(e.do(carol, "GET", joinPath, nil), 200)
	if n := len(now.body["items"].([]any)); n != 2 {
		t.Fatalf("pending joins must not count as participation: %d", n)
	}

	// the department moves to another organization before the approval: nothing is recorded
	e.dir.PutDepartment(organization.Department{ID: "dept-b2", OrgID: "org-a", Name: "Field", Active: true})
	e.must(e.do(approver, "POST", "/v1/approvals/"+b2Approval["id"].(string)+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(b2Approval["id"].(string))), 422)
	e.dir.PutDepartment(organization.Department{ID: "dept-b2", OrgID: "org-b", Name: "Field", Active: true})

	e.must(e.do(approver, "POST", "/v1/approvals/"+b1Approval["id"].(string)+"/decision", map[string]any{"decision": "approve", "reason": "partner lab"}, "If-Match", e.approvalETag(b1Approval["id"].(string))), 200)
	e.must(e.do(approver, "POST", "/v1/approvals/"+b2Approval["id"].(string)+"/decision", map[string]any{"decision": "reject", "reason": "not now"}, "If-Match", e.approvalETag(b2Approval["id"].(string))), 200)
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+b1Approval["id"].(string), nil), 200).body["status"]; st != "EXECUTED" {
		t.Fatalf("approved join must be executed: %v", st)
	}

	list := e.must(e.do(carol, "GET", joinPath, nil), 200)
	items := list.body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("want 3 participations (a2, a3, b1), got %d: %v", len(items), list.body)
	}
	for _, it := range items {
		if it.(map[string]any)["department_id"] == "dept-b2" {
			t.Fatal("rejected cross-org join must not participate")
		}
	}
	if got := e.must(e.do(carol, "GET", "/v1/projects/"+id, nil), 200); got.body["primary_department_id"] != "dept-a1" || got.body["owner_organization_id"] != "org-a" {
		t.Fatalf("participation must not change ownership: %v", got.body)
	}

	// leaving: a reason is required, it is dated, and the history stays
	leavePath := joinPath + "/dept-a2/leave"
	e.must(e.do(carol, "POST", leavePath, map[string]any{}, "If-Match", e.participationETag(id, "dept-a2")), 422)
	e.must(e.do(carol, "POST", joinPath+"/dept-zz/leave", map[string]any{"reason": "x"}, "If-Match", `"1"`), 404)
	beforeLeave := e.clock.Now()
	e.clock.Advance(time.Hour)
	carol = e.token("carol", nil)
	left := e.must(e.do(carol, "POST", leavePath, map[string]any{"reason": "phase finished"}, "If-Match", e.participationETag(id, "dept-a2")), 200)
	if left.body["valid_until"] == nil || left.body["end_reason"] != "phase finished" || left.body["ended_by"] != "u-carol" {
		t.Fatalf("leave not recorded: %v", left.body)
	}
	e.must(e.do(carol, "POST", leavePath, map[string]any{"reason": "again"}, "If-Match", `"1"`), 404)

	current := e.must(e.do(carol, "GET", joinPath, nil), 200).body["items"].([]any)
	if len(current) != 2 {
		t.Fatalf("after leaving, want 2 current participations, got %d", len(current))
	}
	past2 := e.must(e.do(carol, "GET", joinPath+"?at="+beforeLeave.Format(time.RFC3339Nano), nil), 200).body["items"].([]any)
	if len(past2) != 3 {
		t.Fatalf("point-in-time view must still show dept-a2: got %d", len(past2))
	}

	// the journal and outbox carry dated joins and the leave
	var joined, left2 int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND o.topic='plm.project.department_joined.v1'`, id).Scan(&joined)
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND o.topic='plm.project.department_left.v1'`, id).Scan(&left2)
	if joined != 3 || left2 != 1 {
		t.Fatalf("want 3 joined and 1 left events in the outbox, got %d and %d", joined, left2)
	}
	if in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200); in.body["intact"] != true {
		t.Fatalf("chain broken: %v", in.body)
	}
}

// Access: department membership grants nothing; contributors read but cannot manage;
// a governance freeze blocks changes while the project stays readable.
func TestDepartmentParticipationAccessAndFreeze(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	id := newProject(e, alice)
	carol := e.token("carol", nil)
	joinPath := "/v1/projects/" + id + "/departments"
	e.dir.PutDepartment(organization.Department{ID: "dept-a4", OrgID: "org-a", Name: "Legal", Active: true})

	e.must(e.do(alice, "GET", joinPath, nil), 404) // the initiator holds no project role
	e.must(e.do(alice, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "x"}), 404)

	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	erin := e.token("erin", nil)
	e.must(e.do(erin, "GET", joinPath, nil), 200)
	e.must(e.do(erin, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "x"}), 403)

	// freeze: sensitive changes are blocked with 423, reads still work
	e.must(e.write(e.token("approver", []string{"plm-approver"}), "POST", "/v1/projects/"+id+"/freeze",
		map[string]any{"reason": "dispute"}), 200)
	if code := errCode(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a4", "purpose": "legal"})); code != "governance_frozen" {
		t.Fatalf("want governance_frozen, got %q", code)
	}
	e.must(e.do(carol, "GET", joinPath, nil), 200)
}

// DEP-3: one pending cross-organization request per department and project. The
// request is allowed again once the pending one is decided.
func TestSinglePendingCrossOrgRequestPerDepartment(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	approver := setUpOrgBOwner(e) // org-b's owner decides its cross-organization joins (SEC-9)
	joinPath := "/v1/projects/" + id + "/departments"

	first := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab tests"}), 202)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "again"}), 409)

	// other cross-organization departments may still be pending together
	e.dir.PutDepartment(organization.Department{ID: "dept-b2", OrgID: "org-b", Name: "Field", Active: true})
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b2", "purpose": "field tests"}), 202)

	// once the pending request is rejected, a new one for the department is accepted
	aid := first.body["approval"].(map[string]any)["id"].(string)
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "reject", "reason": "not now"}, "If-Match", e.approvalETag(aid)), 200)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "retry"}), 202)
}

// Review fixes: a bounded participation can end early, Leave picks the current
// period when a later one is booked, and an approved cross-org join re-checks the freeze.
func TestDepartmentParticipationBoundedAndFrozenApproval(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	joinPath := "/v1/projects/" + id + "/departments"
	e.dir.PutDepartment(organization.Department{ID: "dept-a5", OrgID: "org-a", Name: "Ops", Active: true})
	now := e.clock.Now()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }

	// current period [now, +2h) and a later one [+3h, +5h) for the same department
	cur := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a5", "purpose": "phase 1", "valid_until": at(2 * time.Hour)}), 201)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a5", "purpose": "phase 2",
		"valid_from": at(3 * time.Hour), "valid_until": at(5 * time.Hour)}), 201)

	e.clock.Advance(time.Hour)
	carol = e.token("carol", nil)
	left := e.must(e.do(carol, "POST", joinPath+"/dept-a5/leave", map[string]any{"reason": "phase 1 done early"}, "If-Match", e.participationETag(id, "dept-a5")), 200)
	if left.body["id"] != cur.body["participation"].(map[string]any)["id"] || left.body["end_reason"] != "phase 1 done early" {
		t.Fatalf("leave must end the current, bounded period: %v", left.body)
	}

	// cross-org request, then a freeze: the approval cannot execute and stays pending
	olga := setUpOrgBOwner(e)
	req := e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-b1", "purpose": "lab"}), 202)
	aid := req.body["approval"].(map[string]any)["id"].(string)
	approver := e.token("approver", []string{"plm-approver"})
	e.must(e.write(approver, "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "audit"}), 200)
	if code := errCode(e.do(olga, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid))); code != "governance_frozen" {
		t.Fatalf("approving into a frozen project: want governance_frozen, got %q", code)
	}
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("failed execution must leave the approval pending: %v", st)
	}
}

// DEP-2: a participating department cannot become the primary department, neither
// when the change is requested nor when an approved change is executed.
func TestParticipatingDepartmentCannotBecomePrimary(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	joinPath := "/v1/projects/" + id + "/departments"
	changePath := "/v1/projects/" + id + "/change-requests"
	e.dir.PutDepartment(organization.Department{ID: "dept-a3", OrgID: "org-a", Name: "QA", Active: true})

	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a2", "purpose": "build"}), 201)

	// refused at request time
	if code := errCode(e.do(carol, "POST", changePath, map[string]any{"kind": "project.primary_department",
		"payload": map[string]any{"department_id": "dept-a2"}, "reason": "hand over"})); code != "conflict" {
		t.Fatalf("request to a participating department: want conflict, got %q", code)
	}

	// a department that is not yet participating can be requested; it joins before the decision
	req := e.must(e.do(carol, "POST", changePath, map[string]any{"kind": "project.primary_department",
		"payload": map[string]any{"department_id": "dept-a3"}, "reason": "hand over"}), 201)
	aid := req.body["id"].(string)
	e.must(e.do(carol, "POST", joinPath, map[string]any{"department_id": "dept-a3", "purpose": "quality"}), 201)

	// refused at execution time, and the approval stays pending
	if code := errCode(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid))); code != "conflict" {
		t.Fatalf("approving a change to a participating department: want conflict, got %q", code)
	}
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("failed execution must leave the approval pending: %v", st)
	}
	if got := e.must(e.do(carol, "GET", "/v1/projects/"+id, nil), 200); got.body["primary_department_id"] != "dept-a1" {
		t.Fatalf("primary department must be unchanged: %v", got.body)
	}
}
