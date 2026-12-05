package tests

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// LIN-11: every decision route locks the project rows of the approval first (ascending id), then the approval
// row. The routes below each hold the approval row in another session and check, with NOWAIT, that the request
// already holds the project row while it waits. On main the request waits on the approval before it takes the
// project row, so these fail there.

// pendingProposal submits a project for review and returns its id, the id of its pending project.approval, and
// the project and approval versions to send in If-Match.
func pendingProposal(t *testing.T, e *env) (projectID, approvalID string, projectVer, approvalVer int64) {
	t.Helper()
	carol := e.token("carol", nil)
	projectID = newProject(e, carol)
	e.must(e.write(carol, "POST", "/v1/projects/"+projectID+"/submit", nil), 200)
	ctx := context.Background()
	if err := e.db.Pool.QueryRow(ctx, `SELECT version FROM projects WHERE id::text=$1`, projectID).Scan(&projectVer); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT id::text, version FROM approvals WHERE project_id::text=$1
		AND kind='project.approval' AND status='PENDING'`, projectID).Scan(&approvalID, &approvalVer); err != nil {
		t.Fatal(err)
	}
	return projectID, approvalID, projectVer, approvalVer
}

// assertProjectLockedBeforeApproval holds the approval row, sends the request, and while it waits checks that
// the request holds the project row (NOWAIT fails with lock_not_available, 55P03). The request must then succeed.
func assertProjectLockedBeforeApproval(t *testing.T, e *env, projectID, approvalID string, send func() resp) {
	t.Helper()
	ctx := context.Background()
	holder, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck
	var holderPID int
	if err := holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT id FROM approvals WHERE id::text=$1 FOR UPDATE`, approvalID); err != nil {
		t.Fatal(err)
	}
	result := make(chan resp, 1)
	go func() { result <- send() }()
	if err := waitForLockWait(e, holderPID); err != nil {
		_ = holder.Rollback(ctx)
		<-result
		t.Fatal(err)
	}
	var n int
	probeErr := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM projects WHERE id::text=$1 FOR UPDATE NOWAIT) x`,
		projectID).Scan(&n)
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-result
	var pg *pgconn.PgError
	if probeErr == nil || !errors.As(probeErr, &pg) || pg.Code != "55P03" {
		t.Fatalf("the request waits on the approval row without holding the project row (approval locked before project, LIN-11); probe: %v", probeErr)
	}
	if r.status != 200 {
		t.Fatalf("decision after the approval is released: want 200, got %d %v", r.status, r.body)
	}
}

func TestDecisionRouteLocksProjectBeforeApproval(t *testing.T) {
	e := setup(t)
	projectID, approvalID, _, approvalVer := pendingProposal(t, e)
	approver := e.token("bob", []string{"plm-approver"})
	assertProjectLockedBeforeApproval(t, e, projectID, approvalID, func() resp {
		return e.do(approver, "POST", "/v1/approvals/"+approvalID+"/decision", map[string]any{"decision": "approve", "reason": "ok"},
			"If-Match", fmt.Sprintf(`"%d"`, approvalVer))
	})
}

func TestCancelRouteLocksProjectBeforeApproval(t *testing.T) {
	e := setup(t)
	projectID, approvalID, _, approvalVer := pendingProposal(t, e)
	carol := e.token("carol", nil) // the requester may cancel
	assertProjectLockedBeforeApproval(t, e, projectID, approvalID, func() resp {
		return e.do(carol, "POST", "/v1/approvals/"+approvalID+"/cancel", map[string]any{"reason": "withdrawn"},
			"If-Match", fmt.Sprintf(`"%d"`, approvalVer))
	})
}

func TestApproveRouteLocksProjectBeforeApproval(t *testing.T) {
	e := setup(t)
	projectID, approvalID, projectVer, _ := pendingProposal(t, e)
	approver := e.token("bob", []string{"plm-approver"})
	assertProjectLockedBeforeApproval(t, e, projectID, approvalID, func() resp {
		return e.do(approver, "POST", "/v1/projects/"+projectID+"/approve", map[string]any{"reason": "ok"},
			"If-Match", fmt.Sprintf(`"%d"`, projectVer))
	})
}

func TestRejectRouteLocksProjectBeforeApproval(t *testing.T) {
	e := setup(t)
	projectID, approvalID, projectVer, _ := pendingProposal(t, e)
	approver := e.token("bob", []string{"plm-approver"})
	assertProjectLockedBeforeApproval(t, e, projectID, approvalID, func() resp {
		return e.do(approver, "POST", "/v1/projects/"+projectID+"/reject", map[string]any{"reason": "no"},
			"If-Match", fmt.Sprintf(`"%d"`, projectVer))
	})
}

// A residual deadlock answers 503 with Retry-After, and the keyed request is rolled back and its key freed, so a
// retry with the same Idempotency-Key runs the decision again instead of replaying the failure (SEC-38).
// The request takes the project row, then waits for the approval row that another session holds. That session then
// waits for the project row, closing the cycle. The request started waiting first, so its deadlock check fires first
// and it is the victim (Postgres aborts the session that detects the cycle).
func TestKeyedDecisionDeadlockAnswers503AndRetryRuns(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	projectID, approvalID, projectVer, _ := pendingProposal(t, e)
	approver := e.token("bob", []string{"plm-approver"})
	ifMatch := fmt.Sprintf(`"%d"`, projectVer)

	holder, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck
	var holderPID int
	if err := holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT id FROM approvals WHERE id::text=$1 FOR UPDATE`, approvalID); err != nil {
		t.Fatal(err)
	}
	result := make(chan resp, 1)
	go func() {
		result <- e.do(approver, "POST", "/v1/projects/"+projectID+"/approve", map[string]any{"reason": "ok"},
			"If-Match", ifMatch, "Idempotency-Key", "k-deadlock")
	}()
	if err := waitForLockWait(e, holderPID); err != nil {
		_ = holder.Rollback(ctx)
		<-result
		t.Fatal(err)
	}
	// Close the cycle: the holder now waits for the project row the request holds.
	closed := make(chan error, 1)
	go func() {
		_, err := holder.Exec(ctx, `SELECT id FROM projects WHERE id::text=$1 FOR UPDATE`, projectID)
		closed <- err
	}()
	// The holder's statement returns once the victim has released the project row (or at once, with no cycle).
	// Its approval lock is released before the request's result is read, so no path waits on the other.
	closedErr := <-closed
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-result
	if closedErr != nil {
		t.Fatalf("the other session should get the project row once the victim is rolled back: %v", closedErr)
	}
	if r.status != 503 {
		t.Fatalf("a deadlock must answer 503, got %d %v", r.status, r.body)
	}
	if r.header.Get("Retry-After") == "" {
		t.Errorf("503 retry_later without Retry-After")
	}
	if code := r.body["error"].(map[string]any)["code"]; code != "retry_later" {
		t.Errorf("error code: want retry_later, got %v", code)
	}

	// The retry with the same key runs the decision: the failure was not stored under the key.
	again := e.do(approver, "POST", "/v1/projects/"+projectID+"/approve", map[string]any{"reason": "ok"},
		"If-Match", ifMatch, "Idempotency-Key", "k-deadlock")
	if again.status != 200 {
		t.Fatalf("retry with the same key: want 200, got %d %v", again.status, again.body)
	}
	if again.header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("retry replayed the stored response instead of running the decision")
	}
}
