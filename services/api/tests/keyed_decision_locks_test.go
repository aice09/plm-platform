package tests

import (
	"context"
	"fmt"
	"testing"
)

// SEC-38 and LIN-11: a keyed request runs its handler in one transaction, and its pre-reads (visibility, 404) take
// no row locks. Its lock order is the plain one: the project row first, then the approval row.
func TestKeyedDecisionTakesProjectLockBeforeTheApproval(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	approver := e.token("bob", []string{"plm-approver"})
	var ver int64
	if err := e.db.Pool.QueryRow(ctx, `SELECT version FROM projects WHERE id::text=$1`, id).Scan(&ver); err != nil {
		t.Fatal(err)
	}

	// hold the approval row: the keyed decision reaches the service and waits on it
	holder, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck
	var holderPID int
	if err := holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT id FROM approvals WHERE project_id::text=$1 AND kind='project.approval' FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}

	result := make(chan resp, 1)
	go func() {
		result <- e.do(approver, "POST", "/v1/projects/"+id+"/approve", map[string]any{"reason": "ok"},
			"If-Match", fmt.Sprintf(`"%d"`, ver), "Idempotency-Key", "k-lock-order")
	}()
	if err := waitForLockWait(e, holderPID); err != nil {
		t.Fatal(err)
	}
	// NOWAIT: an error means another session holds the project row, as the keyed decision does while it waits (LIN-11)
	var n int
	probeErr := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM projects WHERE id::text=$1 FOR UPDATE NOWAIT) x`, id).Scan(&n)
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-result
	if probeErr == nil {
		t.Fatalf("the keyed decision waits on the approval without holding the project row (LIN-11); status %d", r.status)
	}
	if r.status != 200 {
		t.Fatalf("keyed decision after the approval is released: want 200, got %d %v", r.status, r.body)
	}
}

// Keyed and plain decisions on one project, sent at once: neither may fail with a server error (a deadlock
// surfaces as 500). One of the two takes the decision; the other is refused as no longer pending or stale.
func TestConcurrentKeyedAndPlainDecisionsNeverDeadlock(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	approver := e.token("bob", []string{"plm-approver"})
	var ver int64
	if err := e.db.Pool.QueryRow(ctx, `SELECT version FROM projects WHERE id::text=$1`, id).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	ifMatch := fmt.Sprintf(`"%d"`, ver)
	path := "/v1/projects/" + id + "/approve"
	result := make(chan resp, 2)
	go func() {
		result <- e.do(approver, "POST", path, map[string]any{"reason": "ok"}, "If-Match", ifMatch, "Idempotency-Key", "k-race")
	}()
	go func() {
		result <- e.do(approver, "POST", path, map[string]any{"reason": "ok"}, "If-Match", ifMatch)
	}()
	ok := 0
	for range 2 {
		r := <-result
		if r.status >= 500 {
			t.Fatalf("concurrent decision failed with %d %v", r.status, r.body)
		}
		if r.status == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("exactly one decision takes effect, got %d", ok)
	}
}
