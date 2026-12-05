package tests

import "testing"

// SEC-42: deciding and cancelling an approval are governed writes on the approval's version. A missing header is
// 428, a stale one 412, and the current version goes through.

func TestApprovalDecisionRequiresTheApprovalVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	aid := requestExternal(e, carol, newProject(e, carol), "ext")
	approver := e.token("approver", []string{"plm-approver"})
	path := "/v1/approvals/" + aid + "/decision"
	body := map[string]any{"decision": "approve", "reason": "ok"}

	if r := e.do(approver, "POST", path, body); r.status != 428 || errCode(r) != "precondition_required" {
		t.Fatalf("without If-Match: want 428 precondition_required, got %d %s", r.status, errCode(r))
	}
	e.must(e.do(approver, "POST", path, body, "If-Match", `"999"`), 412)
	e.must(e.do(approver, "POST", path, body, "If-Match", e.approvalETag(aid)), 200)
}

func TestApprovalCancelRequiresTheApprovalVersion(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	aid := requestExternal(e, carol, newProject(e, carol), "ext")
	path := "/v1/approvals/" + aid + "/cancel"

	if r := e.do(carol, "POST", path, nil); r.status != 428 || errCode(r) != "precondition_required" {
		t.Fatalf("without If-Match: want 428 precondition_required, got %d %s", r.status, errCode(r))
	}
	e.must(e.do(carol, "POST", path, nil, "If-Match", `"999"`), 412)
	e.must(e.do(carol, "POST", path, nil, "If-Match", e.approvalETag(aid)), 200)
}
