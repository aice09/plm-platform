package tests

import (
	"context"
	"sync"
	"testing"

	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
)

// GOV-2: approval policies are ordered steps with quorums (spec §11.6). These tests cover the
// step order, quorum counting, separation of duties at every step, rejection, the execution
// point and the snapshot of steps on open approvals.

// pendingApprovalID returns the id of the single pending approval visible to tok.
func pendingApprovalID(e *env, tok string) string {
	e.t.Helper()
	items := e.must(e.do(tok, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)
	if len(items) != 1 {
		e.t.Fatalf("want 1 pending approval, got %d", len(items))
	}
	return items[0].(map[string]any)["id"].(string)
}

func setPolicy(e *env, kind string, steps []map[string]any) {
	e.t.Helper()
	admin := e.token("bob", []string{"plm-admin"})
	e.must(e.do(admin, "PUT", "/v1/admin/approval-policies/"+kind, map[string]any{"steps": steps, "reason": "test policy"}), 200)
}

func projectStatus(e *env, tok, id string) string {
	e.t.Helper()
	return e.must(e.do(tok, "GET", "/v1/projects/"+id, nil), 200).body["status"].(string)
}

func TestApprovalMatrixRunsStepsInOrder(t *testing.T) {
	e := setup(t)
	setPolicy(e, "project.approval", []map[string]any{{"role": "plm-approver", "quorum": 2}, {"role": "plm-security", "quorum": 1}})
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	auditor := e.token("auditor", []string{"plm-auditor"})
	approverA := e.token("approver", []string{"plm-approver"})
	erin := e.token("erin", []string{"plm-approver"})
	dave := e.token("dave", []string{"plm-security"})

	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	aid := pendingApprovalID(e, approverA)
	decide := func(tok, decision string) resp {
		return e.do(tok, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": decision, "reason": "ok"}, "If-Match", e.approvalETag(aid))
	}
	detail := func() map[string]any { return e.must(e.do(auditor, "GET", "/v1/approvals/"+aid, nil), 200).body }

	// the requester and the initiator never decide, at any step
	e.must(decide(e.token("carol", []string{"plm-approver"}), "approve"), 403)
	e.must(decide(e.token("alice", []string{"plm-approver"}), "approve"), 403)
	// a step needs its role
	e.must(decide(dave, "approve"), 403)

	// step 1 needs two distinct approvers: one approval is not enough, and the same person cannot count twice
	e.must(decide(approverA, "approve"), 200)
	if a := detail(); a["status"] != "PENDING" || a["current_step"] != float64(1) || len(a["decisions"].([]any)) != 1 {
		t.Fatalf("after one of two approvals: %v", a)
	}
	e.must(decide(approverA, "approve"), 403)
	// the queue shows step 1 to plm-approver holders only
	if n := len(e.must(e.do(dave, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)); n != 0 {
		t.Fatalf("security reviewer must not see a step that is not theirs yet, got %d", n)
	}

	// quorum met: step 2 opens for plm-security; the change is still not executed
	e.must(decide(erin, "approve"), 200)
	if a := detail(); a["status"] != "PENDING" || a["current_step"] != float64(2) || a["required_role"] != "plm-security" {
		t.Fatalf("step 2 must open: %v", a)
	}
	if st := projectStatus(e, carol, id); st != "PROPOSED" {
		t.Fatalf("a proposal must not be approved before the last step, got %s", st)
	}
	e.must(decide(erin, "approve"), 403) // erin decided step 1 and does not hold plm-security
	if n := len(e.must(e.do(dave, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)); n != 1 {
		t.Fatalf("security reviewer must see step 2 in the queue, got %d", n)
	}

	// the last step executes the change exactly once
	e.must(decide(dave, "approve"), 200)
	if st := projectStatus(e, carol, id); st != "APPROVED" {
		t.Fatalf("after the last step the project is approved, got %s", st)
	}
	a := detail()
	if a["status"] != "EXECUTED" || len(a["decisions"].([]any)) != 3 {
		t.Fatalf("approval must be executed with three decisions: %v", a)
	}
}

func TestApprovalMatrixRejectionEndsTheApproval(t *testing.T) {
	e := setup(t)
	setPolicy(e, "project.approval", []map[string]any{{"role": "plm-approver", "quorum": 1}, {"role": "plm-security", "quorum": 1}})
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	approverA := e.token("approver", []string{"plm-approver"})
	dave := e.token("dave", []string{"plm-security"})

	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	aid := pendingApprovalID(e, approverA)
	e.must(e.do(approverA, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)
	// a rejection at the second step ends the whole approval, whatever the earlier steps said
	e.must(e.do(dave, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "reject", "reason": "scope unclear"}, "If-Match", e.approvalETag(aid)), 200)

	if st := e.must(e.do(dave, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "REJECTED" {
		t.Fatalf("rejected approval must be REJECTED, got %v", st)
	}
	if st := projectStatus(e, carol, id); st != "REJECTED" {
		t.Fatalf("rejected proposal must be REJECTED, got %s", st)
	}
}

func TestApprovalMatrixOneDecisionPerPersonAcrossSteps(t *testing.T) {
	e := setup(t)
	setPolicy(e, "project.approval", []map[string]any{{"role": "plm-approver", "quorum": 1}, {"role": "plm-security", "quorum": 1}})
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	both := e.token("dave", []string{"plm-approver", "plm-security"})

	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	aid := pendingApprovalID(e, both)
	e.must(e.do(both, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)
	// dave holds the role of step 2 too, but has already decided this approval
	e.must(e.do(both, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	if st := projectStatus(e, carol, id); st != "PROPOSED" {
		t.Fatalf("one person must not satisfy two steps, project is %s", st)
	}
}

func TestApprovalKeepsTheStepsItWasOpenedWith(t *testing.T) {
	e := setup(t)
	setPolicy(e, "project.approval", []map[string]any{{"role": "plm-security", "quorum": 1}})
	id := newProject(e, e.token("alice", nil))
	carol := e.token("carol", nil)
	dave := e.token("dave", []string{"plm-security"})
	approverA := e.token("approver", []string{"plm-approver"})

	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	aid := pendingApprovalID(e, dave)
	// the policy changes while the proposal waits to two steps with a quorum of two:
	// the open approval keeps its one plm-security step
	setPolicy(e, "project.approval", []map[string]any{{"role": "plm-approver", "quorum": 2}, {"role": "plm-approver", "quorum": 1}})

	e.must(e.do(approverA, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 403)
	e.must(e.do(dave, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid)), 200)
	if st := projectStatus(e, carol, id); st != "APPROVED" {
		t.Fatalf("the open approval must complete under its own steps, project is %s", st)
	}
}

func TestApprovalPolicyDefaultsAndValidation(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})

	// nothing stored: every kind is the single-step default, so current behaviour is unchanged
	items := e.must(e.do(admin, "GET", "/v1/admin/approval-policies", nil), 200).body["items"].([]any)
	if len(items) != len(gdomain.Kinds) {
		t.Fatalf("want one policy per approval kind, got %d", len(items))
	}
	for _, it := range items {
		p := it.(map[string]any)
		steps := p["steps"].([]any)
		if p["default"] != true || len(steps) != 1 || steps[0].(map[string]any)["role"] != "plm-approver" || steps[0].(map[string]any)["quorum"] != float64(1) {
			t.Fatalf("default policy of %v: %v", p["kind"], p)
		}
	}

	bad := map[string]struct {
		kind string
		body map[string]any
		want int
	}{
		"platform admin cannot decide":    {"project.approval", map[string]any{"steps": []map[string]any{{"role": "plm-admin", "quorum": 1}}, "reason": "x"}, 422},
		"read-only auditor cannot decide": {"project.approval", map[string]any{"steps": []map[string]any{{"role": "plm-auditor", "quorum": 1}}, "reason": "x"}, 422},
		"unlisted role cannot decide":     {"project.approval", map[string]any{"steps": []map[string]any{{"role": "plm-finance", "quorum": 1}}, "reason": "x"}, 422},
		"quorum zero":                     {"project.approval", map[string]any{"steps": []map[string]any{{"role": "plm-approver", "quorum": 0}}, "reason": "x"}, 422},
		"too many steps":                  {"project.approval", map[string]any{"steps": make6(), "reason": "x"}, 422},
		"no steps":                        {"project.approval", map[string]any{"steps": []map[string]any{}, "reason": "x"}, 422},
		"no reason":                       {"project.approval", map[string]any{"steps": []map[string]any{{"role": "plm-approver", "quorum": 1}}}, 422},
		"unknown kind":                    {"project.nothing", map[string]any{"steps": []map[string]any{{"role": "plm-approver", "quorum": 1}}, "reason": "x"}, 404},
	}
	for name, tc := range bad {
		t.Run(name, func(t *testing.T) {
			e.must(e.do(admin, "PUT", "/v1/admin/approval-policies/"+tc.kind, tc.body), tc.want)
		})
	}

	// administration is for platform administrators only
	approver := e.token("approver", []string{"plm-approver"})
	e.must(e.do(approver, "GET", "/v1/admin/approval-policies", nil), 403)
	e.must(e.do(approver, "PUT", "/v1/admin/approval-policies/project.approval",
		map[string]any{"steps": []map[string]any{{"role": "plm-approver", "quorum": 1}}, "reason": "x"}), 403)
}

func make6() []map[string]any {
	out := make([]map[string]any, 6)
	for i := range out {
		out[i] = map[string]any{"role": "plm-approver", "quorum": 1}
	}
	return out
}

// Concurrent policy changes of one kind are serialized, so each audit row's before state is the
// previous row's after state. Without the per-kind lock, two changes could both record the same "before".
func TestConcurrentPolicyChangesAuditTheirPredecessor(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			steps := []map[string]any{{"role": "plm-approver", "quorum": i%3 + 1}}
			statuses[i] = e.do(admin, "PUT", "/v1/admin/approval-policies/project.close",
				map[string]any{"steps": steps, "reason": "concurrent"}).status
		}(i)
	}
	wg.Wait()
	for i, s := range statuses {
		if s != 200 {
			t.Fatalf("change %d: want 200, got %d", i, s)
		}
	}
	var broken int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM (
		SELECT before_state, LAG(after_state) OVER (ORDER BY id) AS prev FROM admin_audit WHERE target='project.close') t
		WHERE prev IS NOT NULL AND before_state->'steps' <> prev->'steps'`).Scan(&broken); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit WHERE target='project.close'`).Scan(&n); err != nil || n != len(statuses) {
		t.Fatalf("want %d audit rows, got %d (%v)", len(statuses), n, err)
	}
	if broken != 0 {
		t.Fatalf("%d audit rows record a before state that is not the previous change's after state", broken)
	}
}
