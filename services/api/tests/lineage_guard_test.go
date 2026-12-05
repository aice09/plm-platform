package tests

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// LIN-9, LIN-6, LIN-3 and the cancel path: overlapping changes are serialized, lineage approvals are visible only to
// readers of every involved project, the closure facts of a project that a split or merge ends refuse the change,
// and a requester can withdraw a pending lineage request.

// openConcurrently sends the requests at the same moment and returns their status codes, in order.
func openConcurrently(e *env, reqs ...func() resp) []int {
	var wg sync.WaitGroup
	start := make(chan struct{})
	codes := make([]int, len(reqs))
	for i, send := range reqs {
		wg.Add(1)
		go func(i int, send func() resp) {
			defer wg.Done()
			<-start
			codes[i] = send().status
		}(i, send)
	}
	close(start)
	wg.Wait()
	return codes
}

// exactlyOneOpened asserts that one of the two concurrent requests opened (201) and the other was refused (409).
func exactlyOneOpened(t *testing.T, codes []int) {
	t.Helper()
	opened := 0
	for _, c := range codes {
		switch c {
		case 201:
			opened++
		case 409:
		default:
			t.Fatalf("unexpected status %d in %v", c, codes)
		}
	}
	if opened != 1 {
		t.Fatalf("overlapping requests must open exactly one approval, got %v", codes)
	}
}

// Two lineage requests with different anchors that share a project. Each names the other's anchor, so under READ
// COMMITTED both could pass the pending checks unless the lock serializes them. Repeated, because the race is timing.
func TestLineageOverlappingRequestsOpenOneAtATime(t *testing.T) {
	for i := 0; i < 8; i++ {
		e := setup(t)
		carol := e.token("carol", nil)
		shared := liveProject(t, e, "bob", "carol")
		survivor := liveProject(t, e, "bob", "carol")
		other := liveProject(t, e, "bob", "carol")
		child := fresh(e, "bob", "carol")
		codes := openConcurrently(e,
			func() resp {
				return lnRequest(e, carol, survivor, "project.merge", map[string]any{"predecessor_ids": []string{shared, other}})
			},
			func() resp {
				return lnRequest(e, carol, shared, "project.spin_off", map[string]any{"child_ids": []string{child}})
			})
		exactlyOneOpened(t, codes)
	}
}

// A lineage request and a non-lineage change on the same project, in flight together: one opens, one is refused.
func TestLineageAndOtherChangeOnSameProjectOpenOneAtATime(t *testing.T) {
	for i := 0; i < 8; i++ {
		e := setup(t)
		carol := e.token("carol", nil)
		src := liveProject(t, e, "bob", "carol")
		c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
		codes := openConcurrently(e,
			func() resp {
				return lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}})
			},
			func() resp {
				return lnRequest(e, carol, src, "project.classification", map[string]any{"classification": "INTERNAL"})
			})
		exactlyOneOpened(t, codes)
	}
}

// A reader of the anchor who cannot read another involved project does not see the lineage approval, and the refusal
// for a change on the anchor names neither the approval nor the hidden project (LIN-6).
func TestLineageApprovalHiddenFromReaderOfOnlyPartOfIt(t *testing.T) {
	e := setup(t)
	dave := e.token("dave", nil)
	anchor := liveProject(t, e, "dave", "carol") // dave is sponsor: he reads the anchor
	hidden := fresh(e, "bob", "carol")           // dave cannot read this child
	id := e.must(lnRequest(e, e.token("carol", nil), anchor, "project.spin_off", map[string]any{"child_ids": []string{hidden}}), 201).body["id"].(string)

	e.must(e.do(dave, "GET", "/v1/approvals/"+id, nil), 404)
	for _, it := range e.must(e.do(dave, "GET", "/v1/approvals?project="+anchor, nil), 200).body["items"].([]any) {
		if it.(map[string]any)["id"] == id {
			t.Fatalf("a reader of only part of the change must not list it")
		}
	}
	e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+id, nil), 200)

	r := e.do(dave, "POST", "/v1/projects/"+anchor+"/change-requests",
		map[string]any{"kind": "project.classification", "payload": map[string]any{"classification": "INTERNAL"}, "reason": "x"})
	if r.status != 409 {
		t.Fatalf("a change on the anchor is refused while the lineage change is pending: %d", r.status)
	}
	text := fmt.Sprint(r.body)
	if strings.Contains(text, id) || strings.Contains(text, hidden) {
		t.Fatalf("the refusal must not name the approval or a hidden project: %s", text)
	}
}

// The source of a split and the predecessors of a merge may not be ended while they carry a closure fact that
// blocks (an active external grant). A spin-off leaves its parent live and is not refused for it.
func TestLineageRefusedWhileEndingProjectHasBlockingClosureFacts(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	decide(e, requestExternal(e, carol, src, "ext"), "approve")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")

	e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 409)

	pred := liveProject(t, e, "bob", "carol")
	decide(e, requestExternal(e, carol, pred, "ext"), "approve")
	survivor := liveProject(t, e, "bob", "carol")
	e.must(lnRequest(e, carol, survivor, "project.merge", map[string]any{"predecessor_ids": []string{pred, liveProject(t, e, "bob", "carol")}}), 409)

	e.must(lnRequest(e, carol, src, "project.spin_off", map[string]any{"child_ids": []string{fresh(e, "bob", "carol")}}), 201)
}

// Resources that are open when the split is requested refuse it.
func TestLineageRefusedWhileSourceHasOpenResources(t *testing.T) {
	e, m := setupRMS(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	grant(t, m, src, 10)
	e.must(e.do(carol, "POST", requestPath(src), gpuRequest()), 202)
	e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{fresh(e, "bob", "carol"), fresh(e, "bob", "carol")}}), 409)
}

// The closure facts are read again when the split is decided. A resource request opened on the source while the split
// is pending makes the decision refused: the approval stays PENDING and nothing is linked.
func TestLineageClosureFactsAreCheckedAgainAtExecution(t *testing.T) {
	e, m := setupRMS(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	grant(t, m, src, 10)
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	id := e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)
	e.must(e.do(carol, "POST", requestPath(src), gpuRequest()), 202)

	if r := lnDecide(e, id, "approve"); errCode(r) != "conflict" {
		t.Fatalf("a split of a source with open resources must be refused at execution: %d %s", r.status, errCode(r))
	}
	approval := e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+id, nil), 200)
	if approval.body["status"] != "PENDING" || totalLinks(t, e) != 0 || statusOf(t, e, src) != "ACTIVE" {
		t.Fatalf("the refused decision must leave the approval pending and nothing linked")
	}
}

// Deterministic check of the LIN-9 lock. While another transaction holds the advisory lock of a payload project, a
// lineage request that involves it must wait. The key is the one governance takes ("project_change:" + id). Without
// the lock the request returns at once, and the overlapping-request tests above can pass by timing alone.
func TestLineageRequestWaitsForProjectLock(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	survivor := liveProject(t, e, "bob", "carol")
	held := liveProject(t, e, "bob", "carol")
	pred := liveProject(t, e, "bob", "carol")

	tx, err := e.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "project_change:"+held); err != nil {
		t.Fatal(err)
	}
	done := make(chan resp, 1)
	go func() {
		done <- lnRequest(e, carol, survivor, "project.merge", map[string]any{"predecessor_ids": []string{held, pred}})
	}()
	select {
	case r := <-done:
		_ = tx.Rollback(t.Context())
		t.Fatalf("the request returned (%d) while another transaction held the lock of an involved project", r.status)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.status != 201 {
			t.Fatalf("after the lock is released the request should open: %d", r.status)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the request did not finish after the lock was released")
	}
}

// The decision reads the involved project rows, locking them: while another transaction holds a child's row, the
// decision waits.
func TestLineageDecisionWaitsForProjectLock(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	id := e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)

	tx, err := e.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, c1); err != nil {
		t.Fatal(err)
	}
	done := make(chan resp, 1)
	go func() { done <- lnDecide(e, id, "approve") }()
	select {
	case r := <-done:
		_ = tx.Rollback(t.Context())
		t.Fatalf("the decision returned (%d) while another transaction held the lock of a child", r.status)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.status != 200 {
			t.Fatalf("after the lock is released the decision should apply: %d", r.status)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the decision did not finish after the lock was released")
	}
}

// The inversion from review: a transaction that loads a project row and then takes its advisory lock (the RequestChange
// path, which loads the project inside the unit of work before Open) against a decision that holds the advisory lock
// and waits for the row. The global order is rows first, then advisory locks, so both must finish. The requester's
// transaction is built by hand: it holds the row, asks for the advisory lock, and the decision is in flight meanwhile.
func TestLineageRowAndAdvisoryLocksDoNotInvert(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	id := e.must(lnRequest(e, carol, src, "project.spin_off", map[string]any{"child_ids": []string{fresh(e, "bob", "carol")}}), 201).body["id"].(string)

	tx, err := e.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, src); err != nil {
		t.Fatal(err)
	}
	done := make(chan resp, 1)
	go func() { done <- lnDecide(e, id, "approve") }()
	time.Sleep(300 * time.Millisecond)
	_, lockErr := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "project_change:"+src)
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lockErr != nil {
		t.Fatalf("the requester's advisory lock failed, the transactions deadlocked: %v", lockErr)
	}
	select {
	case r := <-done:
		if r.status != 200 {
			t.Fatalf("the decision must apply once the requester releases its row: %d %v", r.status, r.body)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the decision did not finish")
	}
}

// lowAndHigh returns a live parent and a fresh child whose id sorts below the parent's: the order in which every
// lineage path must lock the two rows is the child first, although the payload names the parent first.
func lowAndHigh(t *testing.T, e *env) (parent, child string) {
	t.Helper()
	// Ids are time-ordered, so the child is created first: it sorts below the parent unless ids tie in one millisecond.
	for i := 0; i < 20; i++ {
		c := fresh(e, "bob", "carol")
		if p := liveProject(t, e, "bob", "carol"); c < p {
			return p, c
		}
	}
	t.Fatal("no fresh child sorted below the parent in 20 tries")
	return "", ""
}

// LIN-9 global order, decision side: a transaction holds the child's row, a decision on the spin-off starts, then the
// transaction takes the parent's row. Rows sorted: the decision waits for the child and the transaction takes the
// parent. Unsorted (the decision locks the parent first): deadlock.
func TestLineageDecisionLocksRowsInIDOrder(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	parent, child := lowAndHigh(t, e)
	id := e.must(lnRequest(e, carol, parent, "project.spin_off", map[string]any{"child_ids": []string{child}}), 201).body["id"].(string)

	tx, err := e.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, child); err != nil {
		t.Fatal(err)
	}
	done := make(chan resp, 1)
	go func() { done <- lnDecide(e, id, "approve") }()
	time.Sleep(300 * time.Millisecond)
	_, lockErr := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, parent)
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lockErr != nil {
		t.Fatalf("the rows were not locked in one order (deadlock): %v", lockErr)
	}
	if r := <-done; r.status != 200 {
		t.Fatalf("the decision must apply: %d %v", r.status, r.body)
	}
}

// LIN-9 global order, request side: the same two rows, now locked by a lineage request. The request must lock the
// child's row before the parent's (the anchor is not locked first).
func TestLineageRequestLocksRowsInIDOrder(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	parent, child := lowAndHigh(t, e)

	tx, err := e.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, child); err != nil {
		t.Fatal(err)
	}
	done := make(chan resp, 1)
	go func() {
		done <- lnRequest(e, carol, parent, "project.spin_off", map[string]any{"child_ids": []string{child}})
	}()
	time.Sleep(300 * time.Millisecond)
	_, lockErr := tx.Exec(t.Context(), `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, parent)
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lockErr != nil {
		t.Fatalf("the request and the transaction locked the rows in opposite orders (deadlock): %v", lockErr)
	}
	if r := <-done; r.status != 201 {
		t.Fatalf("the request must open (a 500 here is the deadlock): %d %v", r.status, r.body)
	}
}

// A requester can withdraw a pending lineage request. That frees the involved projects for other changes.
func TestLineagePendingRequestCanBeCancelled(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	id := e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)

	e.must(lnRequest(e, carol, src, "project.classification", map[string]any{"classification": "INTERNAL"}), 409)
	c := e.must(e.do(carol, "POST", "/v1/approvals/"+id+"/cancel", map[string]any{"reason": "withdrawn"}, "If-Match", e.approvalETag(id)), 200)
	if c.body["status"] != "CANCELLED" {
		t.Fatalf("cancelled approval status: %v", c.body["status"])
	}
	e.must(lnRequest(e, carol, src, "project.classification", map[string]any{"classification": "INTERNAL"}), 201)
	e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{fresh(e, "bob", "carol"), fresh(e, "bob", "carol")}}), 409)
}
