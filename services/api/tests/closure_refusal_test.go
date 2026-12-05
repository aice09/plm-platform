package tests

import (
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// CLS-3: a closure refused at approval execution is journaled (the decision stays pending, the refusal commits).
// CLS-6: refusals of one project and blocking set are coalesced within an hour; the journal chain stays intact.

// outboxFor counts outbox rows of the project's events of the given type.
func outboxFor(t *testing.T, e *env, id, typ string) int {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id = o.event_id
		WHERE ev.project_id=$1 AND ev.type=$2`, id, typ)
}

func TestClosureRefusedAtExecutionIsJournaled(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	startClosure(e, id)
	cr := e.must(requestClose(e, id), 201)
	closeID := cr.body["id"].(string)
	requestExternal(e, e.token("carol", nil), id, "ext") // appears after the request: blocks the execution

	if r := decide(e, closeID, "approve"); r.status != 409 {
		t.Fatalf("execution must be refused, got %d %v", r.status, r.body)
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("the refusal at execution must be journaled once, got %d", n)
	}
	if n := outboxFor(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("the refusal must have one outbox row, got %d", n)
	}
	if st := e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+closeID, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("the refused approval stays pending, got %v", st)
	}
	if st := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200).body["status"]; st != "CLOSING" {
		t.Fatalf("the refused close leaves the project CLOSING, got %v", st)
	}
	in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200)
	if in.body["intact"] != true {
		t.Fatalf("chain broken after an execution refusal: %v", in.body)
	}
}

func TestClosureRefusalsAreCoalesced(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	// grants can only be created while ACTIVE: approve one now, and leave a second request pending
	e.must(decide(e, requestExternal(e, e.token("carol", nil), id, "ext"), "approve"), 200)
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-x"}
	pending := requestExternal(e, e.token("carol", nil), id, "ext2")
	startClosure(e, id) // blocks: access_and_grants and pending_approvals

	for range 3 {
		requestClose(e, id)
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("repeated refusals with one blocking set: want 1 event, got %d", n)
	}
	if n := outboxFor(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("coalesced refusals must not add outbox rows, got %d", n)
	}

	e.clock.Advance(time.Hour)
	requestClose(e, id)
	if n := countEvents(t, e, id, evClosureRefused); n != 2 {
		t.Fatalf("after the window a refusal is journaled again: want 2, got %d", n)
	}

	// rejecting the pending request leaves a different blocking set (the grant alone): its own refusal, at once
	decide(e, pending, "reject")
	if r := requestClose(e, id); r.status != 409 {
		t.Fatalf("active grant must refuse the close, got %d %v", r.status, r.body)
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 3 {
		t.Fatalf("a new blocking set is journaled at once: want 3, got %d", n)
	}
	in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200)
	if in.body["intact"] != true {
		t.Fatalf("chain broken after coalesced refusals: %v", in.body)
	}
}

// Keyed retries of refused requests keep the refusal and replay the 409 without a second journal entry.
func TestClosureRefusalWithIdempotencyKey(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	startClosure(e, id)
	cr := e.must(requestClose(e, id), 201)
	closeID := cr.body["id"].(string)
	requestExternal(e, e.token("carol", nil), id, "ext")

	approver := e.token("approver", []string{"plm-approver"})
	body := map[string]any{"decision": "approve"}
	for i := range 2 {
		r := e.do(approver, "POST", "/v1/approvals/"+closeID+"/decision", body, "Idempotency-Key", "k-close-refused",
			"If-Match", e.approvalETag(closeID))
		if r.status != 409 {
			t.Fatalf("attempt %d: want 409, got %d %v", i, r.status, r.body)
		}
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("the keyed refusal is journaled once, got %d", n)
	}

	ref := e.token("carol", nil)
	req := map[string]any{"kind": "project.close", "reason": "all accepted"}
	for range 2 {
		e.do(ref, "POST", "/v1/projects/"+id+"/change-requests", req, "Idempotency-Key", "k-req-refused")
	}
	if n := countEvents(t, e, id, evClosureRefused); n != 1 {
		t.Fatalf("a keyed request refusal in the same window is coalesced, got %d", n)
	}
}
