package tests

import (
	"context"
	"reflect"
	"testing"
	"time"

	rmsmock "github.com/aice09/plm-platform/services/api/internal/rms/adapters/mock"
	rmsdomain "github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// CLS-1: the closure checklist (spec 13.1). GET evaluates it; a close request is refused
// while a blocking item fails, and the refusal and the evaluation at close are journaled.

const (
	evClosureRefused   = "closure_refused"
	evClosureChecklist = "closure_checklist_evaluated"
)

var checklistKeys = []string{"deliverables", "commitments", "resources", "access_and_grants", "pending_approvals",
	"retention_legal_hold", "backup_snapshot", "contractual_obligations"}

// checklist fetches the closure checklist and returns its body.
func checklist(t *testing.T, e *env, tok, id string) map[string]any {
	t.Helper()
	return e.must(e.do(tok, "GET", "/v1/projects/"+id+"/closure-checklist", nil), 200).body
}

// itemOf returns the checklist item with the given key.
func itemOf(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	for _, it := range body["items"].([]any) {
		if m := it.(map[string]any); m["key"] == key {
			return m
		}
	}
	t.Fatalf("no checklist item %q in %v", key, body)
	return nil
}

func blockingOf(body map[string]any) []string {
	out := []string{}
	for _, b := range body["blocking"].([]any) {
		out = append(out, b.(string))
	}
	return out
}

// startClosure moves an active project to CLOSING as its manager.
func startClosure(e *env, id string) {
	e.must(e.write(e.token("carol", nil), "POST", "/v1/projects/"+id+"/start_closure", map[string]any{"reason": "delivered"}), 200)
}

// requestClose opens the project.close approval as the manager.
func requestClose(e *env, id string) resp {
	return e.do(e.token("carol", nil), "POST", "/v1/projects/"+id+"/change-requests",
		map[string]any{"kind": "project.close", "reason": "all accepted"})
}

// decide records a decision as the approver.
func decide(e *env, approvalID, decision string) resp {
	body := map[string]any{"decision": decision}
	if decision == "reject" {
		body["reason"] = "not yet"
	}
	return e.do(e.token("approver", []string{"plm-approver"}), "POST", "/v1/approvals/"+approvalID+"/decision", body, "If-Match", e.approvalETag(approvalID))
}

func countEvents(t *testing.T, e *env, id, typ string) int {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM project_events WHERE project_id=$1 AND type=$2`, id, typ)
}

func TestClosureChecklistShape(t *testing.T) {
	e := setup(t) // RMS disabled: the resource item is not checked
	id := activeProject(t, e)
	body := checklist(t, e, e.token("carol", nil), id)

	var keys []string
	for _, it := range body["items"].([]any) {
		keys = append(keys, it.(map[string]any)["key"].(string))
	}
	if !reflect.DeepEqual(keys, checklistKeys) {
		t.Fatalf("checklist keys: %v", keys)
	}
	want := map[string]string{"deliverables": "manual", "commitments": "manual", "resources": "not_checked",
		"access_and_grants": "pass", "pending_approvals": "pass", "retention_legal_hold": "manual",
		"backup_snapshot": "manual", "contractual_obligations": "manual"}
	for key, st := range want {
		if got := itemOf(t, body, key)["status"]; got != st {
			t.Errorf("%s: want %s, got %v", key, st, got)
		}
	}
	if body["closable"] != true || len(blockingOf(body)) != 0 {
		t.Fatalf("a clean project must be closable: %v", body)
	}
	if body["status"] != "ACTIVE" || body["code"] == "" {
		t.Fatalf("header: %v", body)
	}
	// without a role on the project the checklist is not found, as the project is
	e.must(e.do(e.token("erin", nil), "GET", "/v1/projects/"+id+"/closure-checklist", nil), 404)
}

// Each blocking rule: the checklist fails, the close request is refused with 409, and the refusal is journaled.
func TestClosureRefusedWhileBlockingItemFails(t *testing.T) {
	cases := map[string]struct {
		rms   bool
		key   string
		setup func(t *testing.T, e *env, id string, m *rmsmock.Port)
	}{
		"open resource request": {rms: true, key: "resources", setup: func(t *testing.T, e *env, id string, m *rmsmock.Port) {
			grant(t, m, id, 10)
			e.must(e.do(e.token("carol", nil), "POST", requestPath(id), gpuRequest()), 202)
		}},
		"allocated resource": {rms: true, key: "resources", setup: func(t *testing.T, e *env, id string, m *rmsmock.Port) {
			grant(t, m, id, 10)
			reqID := e.must(e.do(e.token("carol", nil), "POST", requestPath(id), gpuRequest()), 202).body["id"].(string)
			dispatch(t, e)
			dispatch(t, e)
			e.clock.Advance(rmsdomain.PollInterval)
			dispatch(t, e)
			if st := status(t, e, e.token("carol", nil), id, reqID); st["status"] != "SUCCEEDED" {
				t.Fatalf("setup: want SUCCEEDED: %v", st)
			}
		}},
		"active external grant": {key: "access_and_grants", setup: func(t *testing.T, e *env, id string, _ *rmsmock.Port) {
			e.must(decide(e, requestExternal(e, e.token("carol", nil), id, "ext"), "approve"), 200)
		}},
		"pending approval": {key: "pending_approvals", setup: func(t *testing.T, e *env, id string, _ *rmsmock.Port) {
			requestExternal(e, e.token("carol", nil), id, "ext")
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var e *env
			var m *rmsmock.Port
			if c.rms {
				e, m = setupRMS(t)
			} else {
				e = setup(t)
			}
			id := activeProject(t, e)
			c.setup(t, e, id, m) // resource requests need an ACTIVE project, so set up before CLOSING
			startClosure(e, id)

			body := checklist(t, e, e.token("carol", nil), id)
			if it := itemOf(t, body, c.key); it["status"] != "fail" {
				t.Fatalf("%s: want fail, got %v", c.key, it)
			}
			if body["closable"] != false || !reflect.DeepEqual(blockingOf(body), []string{c.key}) {
				t.Fatalf("blocking: %v", body)
			}
			before := countEvents(t, e, id, evClosureRefused)
			r := requestClose(e, id)
			if r.status != 409 || r.body["error"].(map[string]any)["code"] != "conflict" {
				t.Fatalf("close must be refused with 409 conflict, got %d %v", r.status, r.body)
			}
			if got := countEvents(t, e, id, evClosureRefused); got != before+1 {
				t.Fatalf("refusal must be journaled: %d -> %d", before, got)
			}
			if st := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200).body["status"]; st != "CLOSING" {
				t.Fatalf("a refused close leaves the project CLOSING, got %v", st)
			}
			// the refusal is a journal entry like any other: the hash chain still verifies
			in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200)
			if in.body["intact"] != true {
				t.Fatalf("chain broken after a refusal: %v", in.body)
			}
		})
	}
}

// Internal members do not block a close: their access ends with the project's read-only state, as before.
func TestInternalMembershipDoesNotBlockClose(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	e.must(e.do(e.token("carol", nil), "POST", membersPath(id), map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	startClosure(e, id)
	body := checklist(t, e, e.token("carol", nil), id)
	if it := itemOf(t, body, "access_and_grants"); it["status"] != "pass" || body["closable"] != true {
		t.Fatalf("internal membership must not block: %v", body)
	}
	e.must(requestClose(e, id), 201)
}

// A close is refused only when the project is CLOSING; other states keep their own errors and are not journaled as refusals.
func TestCloseOnActiveProjectIsNotARefusal(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	e.must(decide(e, requestExternal(e, e.token("carol", nil), id, "ext"), "approve"), 200)
	r := requestClose(e, id)
	if r.status != 409 || r.body["error"].(map[string]any)["code"] != "invalid_transition" {
		t.Fatalf("close on an ACTIVE project: want invalid_transition, got %d %v", r.status, r.body)
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 0 {
		t.Fatalf("no refusal is journaled outside CLOSING, got %d", n)
	}
}

// The checklist is for people who can request the close; other readers get 403.
func TestClosureChecklistNeedsCloseRight(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	// a contributor reads the project (project.read) but cannot request a close (governance.request)
	e.must(e.do(e.token("carol", nil), "POST", membersPath(id), map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	e.must(e.do(e.token("erin", nil), "GET", "/v1/projects/"+id, nil), 200)
	e.must(e.do(e.token("erin", nil), "GET", "/v1/projects/"+id+"/closure-checklist", nil), 403)
}

// The checklist is evaluated again when the approval executes. A pending approval that
// appears after the request refuses the execution; the close decision stays pending.
func TestClosureRefusedWhenTheApprovalExecutes(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	startClosure(e, id)
	cr := requestClose(e, id)
	if cr.status != 201 {
		t.Fatalf("clean close request: %d %v", cr.status, cr.body)
	}
	closeID := cr.body["id"].(string)
	ext := requestExternal(e, e.token("carol", nil), id, "ext")

	if r := decide(e, closeID, "approve"); r.status != 409 {
		t.Fatalf("execution must be refused while an approval is pending, got %d %v", r.status, r.body)
	}
	approver := e.token("approver", []string{"plm-approver"})
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+closeID, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("a refused close approval stays pending, got %v", st)
	}
	decide(e, ext, "reject")
	e.must(decide(e, closeID, "approve"), 200)
	if st := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200).body["status"]; st != "CLOSED" {
		t.Fatalf("after the blocking approval is gone the close executes: %v", st)
	}
}

// A clean close: an external grant refuses the close until it expires. The evaluation at close is
// journaled, and the refusal before it is too.
func TestClosureSucceedsWhenChecklistPasses(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	e.must(decide(e, requestExternal(e, e.token("carol", nil), id, "ext"), "approve"), 200)
	startClosure(e, id)
	if r := requestClose(e, id); r.status != 409 {
		t.Fatalf("active external grant must refuse the close, got %d", r.status)
	}
	e.clock.Advance(49 * time.Hour) // past the 48-hour grant
	if n, err := e.app.Members.ExpireDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}

	cr := e.must(requestClose(e, id), 201)
	e.must(decide(e, cr.body["id"].(string), "approve"), 200)
	if st := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200).body["status"]; st != "CLOSED" {
		t.Fatalf("close: %v", st)
	}
	if n := countEvents(t, e, id, evClosureChecklist); n != 1 {
		t.Fatalf("want one checklist evaluation at close, got %d", n)
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("want the earlier refusal journaled, got %d", n)
	}
	h := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id+"/history?limit=500", nil), 200).body["items"].([]any)
	seen := map[string]bool{}
	for _, ev := range h {
		seen[ev.(map[string]any)["type"].(string)] = true
	}
	if !seen[evClosureChecklist] || !seen["status_changed"] {
		t.Fatalf("history lacks the checklist evaluation or the status change")
	}
}
