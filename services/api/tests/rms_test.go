package tests

import (
	"context"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	rmsmock "github.com/aice09/plm-platform/services/api/internal/rms/adapters/mock"
	rmsdomain "github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// RMS-1 and RMS-2: project-linked resource requests, asynchronous operation
// tracking, projections and reconciliation, against the in-memory RMS mock.

func setupRMS(t *testing.T) (*env, *rmsmock.Port) {
	e := setup(t)
	m := rmsmock.New()
	e.app.ConnectRMS(m)
	return e, m
}

// activeProject drives a project through submission, governance approval and activation.
func activeProject(t *testing.T, e *env) string {
	t.Helper()
	alice := e.token("alice", nil)
	carol := e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	id := newProject(e, alice)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	items := e.must(e.do(approver, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)
	for _, it := range items {
		a := it.(map[string]any)
		if a["project_id"] == id {
			e.must(e.do(approver, "POST", "/v1/approvals/"+a["id"].(string)+"/decision",
				map[string]any{"decision": "approve", "reason": "fits strategy"}, "If-Match", e.approvalETag(a["id"].(string))), 200)
		}
	}
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/activate", nil), 200)
	return id
}

// grant publishes capacity for gpu_node and a quota for the project.
func grant(t *testing.T, m *rmsmock.Port, projectID string, units int64) {
	t.Helper()
	pid, err := kernel.ParseID(projectID)
	if err != nil {
		t.Fatal(err)
	}
	m.SetCapacity("gpu_node", 100)
	m.SetQuota(pid, "gpu_node", units)
}

func requestPath(projectID string) string { return "/v1/projects/" + projectID + "/resource-requests" }

func gpuRequest() map[string]any {
	return map[string]any{"resource_type": "gpu_node", "quantity": 3, "region": "eu-1", "purpose": "training"}
}

func count(t *testing.T, e *env, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func dispatch(t *testing.T, e *env) int {
	t.Helper()
	n, err := e.app.RMS.Dispatch(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func status(t *testing.T, e *env, tok, projectID, reqID string) map[string]any {
	t.Helper()
	return e.must(e.do(tok, "GET", requestPath(projectID)+"/"+reqID, nil), 200).body
}

// journalCount counts outbox rows of one topic for a project.
func journalCount(t *testing.T, e *env, projectID, topic string) int {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND o.topic=$2`, projectID, topic)
}

const (
	topicStatus    = "plm.project.resource_request_status_changed.v1"
	topicRequested = "plm.project.resource_requested.v1"
	topicDrift     = "plm.project.resource_drift_detected.v1"
)

// RMS-1 and RMS-2: a request is recorded, submitted through the dispatcher and
// reaches SUCCEEDED only after RMS reports the operation finished.
func TestResourceRequestLifecycleToSucceeded(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 4)
	carol := e.token("carol", nil)
	draft := newProject(e, e.token("alice", nil)) // another project, to test scoping

	created := e.must(e.do(carol, "POST", requestPath(id), gpuRequest(), "Idempotency-Key", "req-life-1"), 202)
	reqID := created.body["id"].(string)
	if created.body["status"] != "PENDING" || created.body["quantity"] != float64(3) {
		t.Fatalf("new request: %v", created.body)
	}
	if n := journalCount(t, e, id, topicRequested); n != 1 {
		t.Fatalf("want one requested event in the outbox, got %d", n)
	}
	if m.SubmitCalls() != 0 {
		t.Fatal("recording a request must not call RMS")
	}
	// the same Idempotency-Key sent again before dispatch replays the stored response
	again := e.must(e.do(carol, "POST", requestPath(id), gpuRequest(), "Idempotency-Key", "req-life-1"), 202)
	if again.body["id"] != reqID || count(t, e, `SELECT count(*) FROM rms_resource_requests WHERE project_id=$1`, id) != 1 {
		t.Fatalf("a repeated key must not create a second request: %v", again.body)
	}

	// a request is only visible under its own project
	e.must(e.do(carol, "GET", requestPath(draft)+"/"+reqID, nil), 404)

	// submission: RMS accepts and returns an operation, once, for the repeated key too
	if dispatch(t, e) != 1 {
		t.Fatal("first dispatch should submit the request")
	}
	if m.SubmitCalls() != 1 || m.Operations() != 1 {
		t.Fatalf("one RMS call and one operation expected, got %d and %d", m.SubmitCalls(), m.Operations())
	}
	if st := status(t, e, carol, id, reqID); st["status"] != "RUNNING" || st["rms_operation_id"] == "" {
		t.Fatalf("after submission: %v", st)
	}
	// the operation is polled; RMS is still working, so the next poll waits
	dispatch(t, e)
	if dispatch(t, e) != 0 {
		t.Fatal("a running operation must not be polled again before its interval")
	}
	if st := status(t, e, carol, id, reqID); st["status"] != "RUNNING" {
		t.Fatalf("still running: %v", st)
	}
	if rs := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 200).body["items"].([]any); len(rs) != 0 {
		t.Fatalf("no projection before RMS confirms: %v", rs)
	}

	// RMS reports success: the request and the projection follow
	e.clock.Advance(rmsdomain.PollInterval)
	dispatch(t, e)
	if st := status(t, e, carol, id, reqID); st["status"] != "SUCCEEDED" {
		t.Fatalf("want SUCCEEDED: %v", st)
	}
	rs := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 200).body["items"].([]any)
	if len(rs) != 1 {
		t.Fatalf("want one projection, got %v", rs)
	}
	res := rs[0].(map[string]any)
	if res["quantity"] != float64(3) || res["status"] != "ALLOCATED" || res["request_id"] != reqID {
		t.Fatalf("projection: %v", res)
	}
	if n := journalCount(t, e, id, topicStatus); n != 2 {
		t.Fatalf("want two status events (RUNNING, SUCCEEDED), got %d", n)
	}
	if in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200); in.body["intact"] != true {
		t.Fatalf("journal chain broken: %v", in.body)
	}
	list := e.must(e.do(carol, "GET", requestPath(id), nil), 200).body["items"].([]any)
	if len(list) != 1 {
		t.Fatalf("list: %v", list)
	}
}

// No false completion: a failed operation ends FAILED with a reason and no projection.
func TestResourceRequestLifecycleToFailed(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 4)
	carol := e.token("carol", nil)
	m.FailOperations(true)

	reqID := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string)
	dispatch(t, e) // submit
	dispatch(t, e) // RMS starts the operation
	e.clock.Advance(rmsdomain.PollInterval)
	dispatch(t, e) // RMS reports failure

	st := status(t, e, carol, id, reqID)
	if st["status"] != "FAILED" || st["failure_reason"] == "" {
		t.Fatalf("want FAILED with a reason: %v", st)
	}
	if rs := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 200).body["items"].([]any); len(rs) != 0 {
		t.Fatalf("a failed operation must not create a projection: %v", rs)
	}
	if n := journalCount(t, e, id, topicStatus); n != 2 {
		t.Fatalf("want RUNNING and FAILED status events, got %d", n)
	}
	// a FAILED request is terminal: further dispatches leave it alone
	e.clock.Advance(time.Hour)
	dispatch(t, e)
	carol = e.token("carol", nil) // the earlier token has expired with the clock
	if st := status(t, e, carol, id, reqID); st["status"] != "FAILED" || m.Operations() != 1 {
		t.Fatalf("terminal request changed: %v", st)
	}
}

// Acceptance 21 for RMS: a repeated Idempotency-Key gives one request, and
// retries after transient errors reuse the key. The count is calls, not operations:
// three submit calls (two failed) still produce exactly one RMS operation.
func TestRetriesReuseTheIdempotencyKey(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 10)
	carol := e.token("carol", nil)

	first := e.must(e.do(carol, "POST", requestPath(id), gpuRequest(), "Idempotency-Key", "dup-1"), 202)
	replay := e.must(e.do(carol, "POST", requestPath(id), gpuRequest(), "Idempotency-Key", "dup-1"), 202)
	if replay.body["id"] != first.body["id"] || replay.header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay must return the stored response: %v", replay.body)
	}
	e.must(e.do(carol, "POST", requestPath(id), map[string]any{"resource_type": "gpu_node", "quantity": 9}, "Idempotency-Key", "dup-1"), 422)
	if n := count(t, e, `SELECT count(*) FROM rms_resource_requests WHERE project_id=$1`, id); n != 1 {
		t.Fatalf("duplicate POSTs must create one request, got %d", n)
	}

	// transient RMS failures: retried with exponential backoff, the same key each time
	m.FailNextSubmits(2)
	reqID := first.body["id"].(string)
	dispatch(t, e) // fails: attempt 1
	st := status(t, e, carol, id, reqID)
	if st["status"] != "PENDING" || st["attempts"] != float64(1) || st["last_error"] == "" {
		t.Fatalf("transient failure must keep the request pending: %v", st)
	}
	if dispatch(t, e) != 0 {
		t.Fatal("a backed-off request must wait for its next attempt")
	}
	e.clock.Advance(2 * time.Second)
	dispatch(t, e) // fails: attempt 2
	e.clock.Advance(4 * time.Second)
	dispatch(t, e) // accepted
	if st := status(t, e, carol, id, reqID); st["status"] != "RUNNING" {
		t.Fatalf("after retries: %v", st)
	}
	if m.SubmitCalls() != 3 || m.Operations() != 1 {
		t.Fatalf("want 3 submit calls for one operation, got %d calls and %d operations", m.SubmitCalls(), m.Operations())
	}
}

// A lost response is the dangerous case: RMS accepted, PLM retries with the same key.
func TestLostSubmitResponseDoesNotDuplicateOperation(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 10)
	carol := e.token("carol", nil)

	reqID := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string)
	m.LoseNextSubmitResponses(1)
	dispatch(t, e) // RMS accepts, the answer is lost
	if m.Operations() != 1 || status(t, e, carol, id, reqID)["status"] != "PENDING" {
		t.Fatal("the lost answer must leave the request pending, with one RMS operation")
	}
	e.clock.Advance(2 * time.Second)
	dispatch(t, e) // same key: RMS returns the existing operation
	if st := status(t, e, carol, id, reqID); st["status"] != "RUNNING" {
		t.Fatalf("after the retry: %v", st)
	}
	if m.Operations() != 1 || m.SubmitCalls() != 2 {
		t.Fatalf("want 2 calls and 1 operation, got %d and %d", m.SubmitCalls(), m.Operations())
	}
}

// Acceptance: no resource request for a project that is not active; no RMS call either.
func TestResourceRequestRefusedForInactiveProject(t *testing.T) {
	e, m := setupRMS(t)
	carol := e.token("carol", nil)
	draft := newProject(e, e.token("alice", nil))
	grant(t, m, draft, 10)
	e.must(e.do(carol, "POST", requestPath(draft), gpuRequest()), 409)

	id := activeProject(t, e)
	grant(t, m, id, 10)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/hold", map[string]any{"reason": "budget review"}), 200)
	r := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 409)
	if errCode(r) != "invalid_transition" {
		t.Fatalf("want invalid_transition, got %v", r.body)
	}
	if n := count(t, e, `SELECT count(*) FROM rms_resource_requests`); n != 0 || m.SubmitCalls() != 0 {
		t.Fatalf("refused requests must leave no trace: %d rows, %d RMS calls", n, m.SubmitCalls())
	}
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/resume", nil), 200)
	e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202)
}

// Authorization and quota: sponsors cannot request (no resources.request), the
// quota and capacity come from RMS, and refusals leave no record.
func TestResourceRequestAuthorizationAndQuota(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	carol := e.token("carol", nil)
	e.must(e.do(e.token("bob", nil), "POST", requestPath(id), gpuRequest()), 403)   // sponsor: read only
	e.must(e.do(e.token("alice", nil), "POST", requestPath(id), gpuRequest()), 404) // no role: not visible

	e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 422) // no quota granted by RMS
	pid, _ := kernel.ParseID(id)
	m.SetCapacity("gpu_node", 100)
	m.SetQuota(pid, "gpu_node", 2)
	r := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 422)
	if errCode(r) != "validation_failed" {
		t.Fatalf("quota refusal: %v", r.body)
	}
	m.SetQuota(pid, "gpu_node", 10)
	m.SetCapacity("gpu_node", 2)
	e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 422) // capacity short
	e.must(e.do(carol, "POST", requestPath(id), map[string]any{"resource_type": "GPU", "quantity": 1}), 422)
	e.must(e.do(carol, "POST", requestPath(id), map[string]any{"resource_type": "gpu_node", "quantity": 0}), 422)
	if n := count(t, e, `SELECT count(*) FROM rms_resource_requests`); n != 0 {
		t.Fatalf("refused requests were recorded: %d", n)
	}
}

// Acceptance (RMS-2): without an RMS adapter, the resource endpoints answer 503.
func TestResourceEndpointsFailClosedWithoutRMS(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	carol := e.token("carol", nil)
	r := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 503)
	if errCode(r) != "dependency_unavailable" {
		t.Fatalf("want dependency_unavailable, got %v", r.body)
	}
	e.must(e.do(carol, "GET", requestPath(id), nil), 503)
	e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 503)
	if n := count(t, e, `SELECT count(*) FROM rms_resource_requests`); n != 0 {
		t.Fatalf("nothing may be recorded without RMS: %d", n)
	}
}

// RMS-2 reconciliation: divergence between projections and RMS is recorded as
// drift, and the projection takes the RMS state (RMS is authoritative).
func TestReconciliationRecordsDrift(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 10)
	carol := e.token("carol", nil)
	ctx := context.Background()

	reqID := e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string)
	dispatch(t, e)
	dispatch(t, e)
	e.clock.Advance(rmsdomain.PollInterval)
	dispatch(t, e)
	if st := status(t, e, carol, id, reqID); st["status"] != "SUCCEEDED" {
		t.Fatalf("setup: %v", st)
	}
	rmsID := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 200).body["items"].([]any)[0].(map[string]any)["rms_resource_id"].(string)

	if r, err := e.app.RMS.Reconcile(ctx); err != nil || r.Drift != 0 {
		t.Fatalf("a clean pass must find nothing: %+v %v", r, err)
	}

	m.SetResourceStatus(rmsID, "SUSPENDED") // changed in RMS out of band
	if r, err := e.app.RMS.Reconcile(ctx); err != nil || r.Drift != 1 || r.Projects != 1 {
		t.Fatalf("state mismatch: %+v %v", r, err)
	}
	rs := e.must(e.do(carol, "GET", "/v1/projects/"+id+"/resources", nil), 200).body["items"].([]any)
	if rs[0].(map[string]any)["status"] != "SUSPENDED" {
		t.Fatalf("projection must take the RMS state: %v", rs)
	}
	if n := journalCount(t, e, id, topicDrift); n != 1 {
		t.Fatalf("want one drift event, got %d", n)
	}
	if r, _ := e.app.RMS.Reconcile(ctx); r.Drift != 0 {
		t.Fatalf("the refreshed projection must not drift again: %+v", r)
	}

	m.RemoveResource(rmsID) // released in RMS, still in the projection
	if r, err := e.app.RMS.Reconcile(ctx); err != nil || r.Drift != 1 {
		t.Fatalf("missing in RMS: %+v %v", r, err)
	}
	m.AddResource(rmsdomain.Resource{RMSResourceID: "rms-stray", ProjectID: mustID(t, id), ResourceType: "gpu_node",
		Quantity: 1, Status: "ALLOCATED"})
	// the projection is still missing in RMS, and the stray resource is unknown to PLM
	if r, err := e.app.RMS.Reconcile(ctx); err != nil || r.Drift != 2 {
		t.Fatalf("unknown to PLM: %+v %v", r, err)
	}
	if open := count(t, e, `SELECT count(*) FROM rms_drift WHERE resolved_at IS NULL AND project_id=$1`, id); open != 2 {
		t.Fatalf("want 2 open findings (missing and unknown), got %d", open)
	}
	if n := count(t, e, `SELECT count(*) FROM rms_resources WHERE project_id=$1`, id); n != 1 {
		t.Fatalf("reconciliation must never delete a projection: %d rows", n)
	}
}

func mustID(t *testing.T, s string) kernel.ID {
	t.Helper()
	id, err := kernel.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
