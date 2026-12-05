package tests

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// SEC-43: the project version of a proposal decision is checked in the decision transaction. A project change that
// commits after the caller read the version and before the decision must refuse the decision with 412 and leave the
// approval pending. The change is held open on the project row, so the decision waits on that row, as it does in
// production when a change is in flight.
func TestProposalDecisionRefusesProjectChangeCommittedBeforeTheDecision(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	// bob is the sponsor: he can read the project, and he is neither its initiator nor the requester (carol).
	approver := e.token("bob", []string{"plm-approver"})

	var seen int64
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT version FROM projects WHERE id::text=$1`, id).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	result := make(chan resp, 1)
	err := e.db.Do(context.Background(), func(ctx context.Context) error {
		if _, err := e.db.Q(ctx).Exec(ctx, `UPDATE projects SET version = version + 1 WHERE id::text = $1`, id); err != nil {
			return err
		}
		var writer int
		if err := e.db.Q(ctx).QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&writer); err != nil {
			return err
		}
		// The caller read the version before the change, so its If-Match is the old one.
		go func() {
			result <- e.do(approver, "POST", "/v1/projects/"+id+"/approve", map[string]any{"reason": "ok"},
				"If-Match", fmt.Sprintf(`"%d"`, seen))
		}()
		return waitForLockWait(e, writer)
	})
	if err != nil {
		t.Fatal(err)
	}
	r := <-result
	if r.status != 412 || errCode(r) != "version_mismatch" {
		t.Fatalf("decision after a committed project change: want 412 version_mismatch, got %d %s %v", r.status, errCode(r), r.body)
	}
	var status string
	if err := e.db.Pool.QueryRow(context.Background(),
		`SELECT status FROM approvals WHERE project_id::text=$1 AND kind='project.approval'`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "PENDING" {
		t.Fatalf("the refused decision must leave the approval pending, got %s", status)
	}
}

// waitForLockWait polls until a session is blocked on a lock held by writer.
func waitForLockWait(e *env, writer int) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		if err := e.db.Pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, writer).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("the decision did not wait on the project row")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
