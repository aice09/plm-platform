package tests

import "testing"

// GOV-5: a withdrawn or returned proposal cancels its pending project approval, so
// the approval cannot be decided later and a new submission is not blocked by it.
func TestWithdrawOrReturnCancelsPendingProposalApproval(t *testing.T) {
	cases := []struct {
		name string
		// leave moves the submitted proposal out of review (withdraw or return).
		leave func(e *env, id string)
	}{
		{"withdraw", func(e *env, id string) {
			e.must(e.write(e.token("carol", nil), "POST", "/v1/projects/"+id+"/withdraw", map[string]any{"reason": "rework scope"}), 200)
		}},
		{"return", func(e *env, id string) {
			approver := e.token("approver", []string{"plm-approver"})
			e.must(e.write(approver, "POST", "/v1/projects/"+id+"/start_review", nil), 200)
			e.must(e.write(approver, "POST", "/v1/projects/"+id+"/return", map[string]any{"reason": "missing budget"}), 200)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t)
			id := newProject(e, e.token("alice", nil))
			carol := e.token("carol", nil)
			approver := e.token("approver", []string{"plm-approver"})

			e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
			q := e.must(e.do(approver, "GET", "/v1/approvals?status=PENDING", nil), 200)
			items := q.body["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("want 1 pending approval, got %v", q.body)
			}
			aid := items[0].(map[string]any)["id"].(string)

			tc.leave(e, id)

			if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "CANCELLED" {
				t.Fatalf("pending proposal approval must be cancelled, got %v", st)
			}
			// the cancelled approval cannot be decided, and a new submission is accepted
			if code := errCode(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(aid))); code == "" {
				t.Fatal("deciding a cancelled approval must fail")
			}
			e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
		})
	}
}

// GOV-6: cancelling a proposal in PROPOSED or UNDER_REVIEW cancels its pending
// project approval, like withdraw and return do (GOV-5).
func TestCancelCancelsPendingProposalApproval(t *testing.T) {
	cases := []struct {
		name string
		// review moves the submitted proposal to the state it is cancelled from.
		review func(e *env, id string)
	}{
		{"proposed", func(e *env, id string) {}},
		{"under_review", func(e *env, id string) {
			e.must(e.write(e.token("approver", []string{"plm-approver"}), "POST", "/v1/projects/"+id+"/start_review", nil), 200)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t)
			id := newProject(e, e.token("alice", nil))
			carol := e.token("carol", nil)
			approver := e.token("approver", []string{"plm-approver"})

			e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
			items := e.must(e.do(approver, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("want 1 pending approval, got %d", len(items))
			}
			aid := items[0].(map[string]any)["id"].(string)
			tc.review(e, id)

			e.must(e.write(carol, "POST", "/v1/projects/"+id+"/cancel", map[string]any{"reason": "no longer needed"}), 200)
			if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "CANCELLED" {
				t.Fatalf("pending proposal approval must be cancelled, got %v", st)
			}
		})
	}
}
