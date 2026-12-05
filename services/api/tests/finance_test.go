package tests

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/migrations"
)

// financeCounts reports how many budget versions, finance journal events and
// finance outbox messages the project has. Rejections must leave all three unchanged.
func financeCounts(t *testing.T, e *env, projectID string) (versions, events, outbox int) {
	t.Helper()
	ctx := context.Background()
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM project_budget_versions v
		JOIN project_budgets b ON b.id = v.budget_id WHERE b.project_id=$1`, projectID).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM project_events WHERE project_id=$1
		AND aggregate_type IN ('budget', 'cost_allocation')`, projectID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND ev.aggregate_type IN ('budget', 'cost_allocation')`, projectID).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	return versions, events, outbox
}

func budgetBody(amount int64, base int, reason string) map[string]any {
	return map[string]any{"amount_minor": amount, "currency": "EUR", "base_version": base,
		"impact_assessment": "funds phase 2 of the rover work", "reason": reason}
}

// FIN-1 acceptance: the original and a revision are applied atomically on approval, old versions
// stay intact, the change is point-in-time queryable and it is journalled and sent to the outbox.
func TestBudgetChangeAppliedAtomicallyOnApproval(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	budgets := "/v1/projects/" + id + "/budgets"
	requests := "/v1/projects/" + id + "/budget-change-requests"
	approver := func() string { return e.token("approver", []string{"plm-approver"}) }

	// invalid requests are refused before any approval exists
	e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(0, 0, "x")), 422)
	bad := budgetBody(1000, 0, "x")
	bad["currency"] = "eur"
	e.must(e.do(e.token("carol", nil), "POST", requests, bad), 422)
	noImpact := budgetBody(1000, 0, "x")
	delete(noImpact, "impact_assessment")
	e.must(e.do(e.token("carol", nil), "POST", requests, noImpact), 422)
	e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1000, 0, "")), 422)

	// the original budget is requested, not applied
	orig := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1000000, 0, "initial funding")), 202)
	origApproval := orig.body
	if origApproval["kind"] != "finance.budget_change" || origApproval["status"] != "PENDING" {
		t.Fatalf("want a pending finance.budget_change: %v", origApproval)
	}
	if got := e.must(e.do(e.token("carol", nil), "GET", budgets, nil), 200); got.body["current"] != nil {
		t.Fatalf("nothing may change before approval: %v", got.body)
	}
	// one pending budget change per project
	if code := errCode(e.do(e.token("carol", nil), "POST", requests, budgetBody(2000000, 0, "more"))); code != "conflict" {
		t.Fatalf("second pending change: want conflict, got %q", code)
	}
	e.must(e.do(approver(), "POST", "/v1/approvals/"+origApproval["id"].(string)+"/decision",
		map[string]any{"decision": "approve", "reason": "approved by finance"}, "If-Match", e.approvalETag(origApproval["id"].(string))), 200)
	if e.must(e.do(approver(), "GET", "/v1/approvals/"+origApproval["id"].(string), nil), 200).body["status"] != "EXECUTED" {
		t.Fatal("approved change must be executed")
	}
	cur := e.must(e.do(e.token("carol", nil), "GET", budgets, nil), 200).body["current"].(map[string]any)
	if cur["version_no"] != float64(1) || cur["kind"] != "ORIGINAL" || cur["amount_minor"] != float64(1000000) ||
		cur["currency"] != "EUR" || cur["approval_ref"] != origApproval["id"] {
		t.Fatalf("original budget not applied: %v", cur)
	}
	firstAt := e.clock.Now()

	// a revision: a stale base is refused at request time
	e.clock.Advance(time.Hour)
	e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1200000, 0, "stale")), 409)
	rev := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1200000, 1, "phase 2 scope")), 202)
	e.must(e.do(approver(), "POST", "/v1/approvals/"+rev.body["id"].(string)+"/decision",
		map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(rev.body["id"].(string))), 200)

	all := e.must(e.do(e.token("carol", nil), "GET", budgets, nil), 200).body
	versions := all["versions"].([]any)
	if len(versions) != 2 || all["current"].(map[string]any)["version_no"] != float64(2) {
		t.Fatalf("want versions 1 and 2, current 2: %v", all)
	}
	if first := versions[0].(map[string]any); first["amount_minor"] != float64(1000000) || first["kind"] != "ORIGINAL" {
		t.Fatalf("the original version must not be rewritten: %v", first)
	}
	if revised := versions[1].(map[string]any); revised["kind"] != "REVISED" || revised["amount_minor"] != float64(1200000) {
		t.Fatalf("revision not applied: %v", revised)
	}

	// point in time: before the revision only version 1 was in effect
	past := e.must(e.do(e.token("carol", nil), "GET", budgets+"?at="+firstAt.Format(time.RFC3339Nano), nil), 200).body
	if past["current"].(map[string]any)["version_no"] != float64(1) || len(past["versions"].([]any)) != 1 {
		t.Fatalf("point-in-time budget: %v", past)
	}

	// the change is journalled and in the outbox, and the chain is intact
	versionsN, events, outbox := financeCounts(t, e, id)
	if versionsN != 2 || events != 2 || outbox != 2 {
		t.Fatalf("want 2 versions, 2 events and 2 outbox rows, got %d %d %d", versionsN, events, outbox)
	}
	var topic int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND o.topic='plm.project.budget_changed.v1'`, id).Scan(&topic)
	if topic != 2 {
		t.Fatalf("want 2 budget_changed outbox messages, got %d", topic)
	}
	if in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200); in.body["intact"] != true {
		t.Fatalf("chain broken: %v", in.body)
	}
}

// FIN-1 acceptance: a rejected change leaves no mutation at all.
func TestBudgetRejectedChangeLeavesNothing(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	requests := "/v1/projects/" + id + "/budget-change-requests"
	approver := func() string { return e.token("approver", []string{"plm-approver"}) }

	orig := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1000, 0, "initial")), 202)
	e.must(e.do(approver(), "POST", "/v1/approvals/"+orig.body["id"].(string)+"/decision",
		map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(orig.body["id"].(string))), 200)
	beforeV, beforeE, beforeO := financeCounts(t, e, id)

	rev := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(5000, 1, "double it")), 202)
	// a rejection needs a reason
	e.must(e.do(approver(), "POST", "/v1/approvals/"+rev.body["id"].(string)+"/decision",
		map[string]any{"decision": "reject", "reason": ""}, "If-Match", e.approvalETag(rev.body["id"].(string))), 422)
	e.must(e.do(approver(), "POST", "/v1/approvals/"+rev.body["id"].(string)+"/decision",
		map[string]any{"decision": "reject", "reason": "not this year"}, "If-Match", e.approvalETag(rev.body["id"].(string))), 200)

	if st := e.must(e.do(approver(), "GET", "/v1/approvals/"+rev.body["id"].(string), nil), 200).body["status"]; st != "REJECTED" {
		t.Fatalf("want REJECTED, got %v", st)
	}
	if v, ev, o := financeCounts(t, e, id); v != beforeV || ev != beforeE || o != beforeO {
		t.Fatalf("rejection mutated finance state: versions %d->%d events %d->%d outbox %d->%d", beforeV, v, beforeE, ev, beforeO, o)
	}
	cur := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id+"/budgets", nil), 200).body["current"].(map[string]any)
	if cur["version_no"] != float64(1) || cur["amount_minor"] != float64(1000) {
		t.Fatalf("the approved budget must stand: %v", cur)
	}
	// nothing is pending any more, so a new request is accepted
	e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(5000, 1, "again")), 202)
}

// A governed change that cannot be applied (the project is frozen) stays pending and writes nothing.
func TestBudgetFailedExecutionStaysPending(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	requests := "/v1/projects/" + id + "/budget-change-requests"
	approver := func() string { return e.token("approver", []string{"plm-approver"}) }

	orig := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(1000, 0, "initial")), 202)
	e.must(e.do(approver(), "POST", "/v1/approvals/"+orig.body["id"].(string)+"/decision",
		map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(orig.body["id"].(string))), 200)

	rev := e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(2000, 1, "grow")), 202)
	e.must(e.write(approver(), "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "audit"}), 200)
	beforeV, beforeE, beforeO := financeCounts(t, e, id)
	if code := errCode(e.do(approver(), "POST", "/v1/approvals/"+rev.body["id"].(string)+"/decision",
		map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(rev.body["id"].(string)))); code != "governance_frozen" {
		t.Fatalf("approving into a frozen project: want governance_frozen, got %q", code)
	}
	if st := e.must(e.do(approver(), "GET", "/v1/approvals/"+rev.body["id"].(string), nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("failed execution must leave the approval pending, got %v", st)
	}
	if v, ev, o := financeCounts(t, e, id); v != beforeV || ev != beforeE || o != beforeO {
		t.Fatal("a failed execution must not write any finance state")
	}
	// while frozen, new requests are refused and reads still work
	e.must(e.do(e.token("carol", nil), "POST", requests, budgetBody(3000, 1, "more")), 423)
	e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id+"/budgets", nil), 200)
}

// FIN-2 acceptance: cost allocations are effective-dated, and a point-in-time query still shows the
// cost center and department that were allocated before a primary department transfer.
func TestCostAllocationHistoryAfterPrimaryDepartmentTransfer(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	allocations := "/v1/projects/" + id + "/cost-allocations"
	requests := "/v1/projects/" + id + "/cost-allocation-requests"
	approver := func() string { return e.token("approver", []string{"plm-approver"}) }
	approve := func(approval resp) {
		e.must(e.do(approver(), "POST", "/v1/approvals/"+approval.body["id"].(string)+"/decision",
			map[string]any{"decision": "approve", "reason": "ok"}, "If-Match", e.approvalETag(approval.body["id"].(string))), 200)
	}

	planA := map[string]any{"reason": "split work", "lines": []any{
		map[string]any{"cost_center": "CC-100", "department_id": "dept-a1", "basis_points": 6000},
		map[string]any{"cost_center": "CC-200", "department_id": "dept-a2", "basis_points": 4000},
	}}
	approve(e.must(e.do(e.token("carol", nil), "POST", requests, planA), 202))
	atA := e.clock.Now()
	items := e.must(e.do(e.token("carol", nil), "GET", allocations, nil), 200).body["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["organization_id"] != "org-a" {
		t.Fatalf("plan A not recorded: %v", items)
	}

	// the primary department moves from dept-a1 to dept-a2 through the governed project change
	e.clock.Advance(time.Hour)
	change := e.must(e.do(e.token("carol", nil), "POST", "/v1/projects/"+id+"/change-requests",
		map[string]any{"kind": "project.primary_department", "payload": map[string]any{"department_id": "dept-a2"},
			"reason": "ownership of the rover work moves"}), 201)
	approve(change)
	if got := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200); got.body["primary_department_id"] != "dept-a2" {
		t.Fatalf("primary department did not move: %v", got.body)
	}
	// after the transfer, plan A is still what is in effect and still names dept-a1
	after := e.must(e.do(e.token("carol", nil), "GET", allocations, nil), 200).body["items"].([]any)
	if len(after) != 2 || after[0].(map[string]any)["department_id"] != "dept-a1" {
		t.Fatalf("allocation must keep its department after the transfer: %v", after)
	}

	// plan B replaces plan A from now on
	e.clock.Advance(time.Hour)
	planB := map[string]any{"reason": "rebalance", "lines": []any{
		map[string]any{"cost_center": "CC-300", "department_id": "dept-a2", "basis_points": 10000},
	}}
	approve(e.must(e.do(e.token("carol", nil), "POST", requests, planB), 202))
	current := e.must(e.do(e.token("carol", nil), "GET", allocations, nil), 200).body["items"].([]any)
	if len(current) != 1 || current[0].(map[string]any)["cost_center"] != "CC-300" {
		t.Fatalf("plan B must be in effect now: %v", current)
	}

	// the point-in-time view still shows plan A, closed at the moment plan B started
	past := e.must(e.do(e.token("carol", nil), "GET", allocations+"?at="+atA.Format(time.RFC3339Nano), nil), 200).body["items"].([]any)
	if len(past) != 2 {
		t.Fatalf("point-in-time view must show plan A: %v", past)
	}
	for _, it := range past {
		row := it.(map[string]any)
		if row["valid_until"] == nil || row["organization_id"] != "org-a" {
			t.Fatalf("plan A rows must be closed and keep org-a: %v", row)
		}
	}

	// each approved plan is journalled and in the outbox, and the chain stays intact
	var planEvents int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox o JOIN project_events ev ON ev.id=o.event_id
		WHERE ev.project_id=$1 AND o.topic='plm.project.cost_allocation_changed.v1'`, id).Scan(&planEvents)
	if planEvents != 2 {
		t.Fatalf("want 2 cost_allocation_changed outbox messages, got %d", planEvents)
	}
	if in := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/projects/"+id+"/integrity", nil), 200); in.body["intact"] != true {
		t.Fatalf("chain broken: %v", in.body)
	}
}

// Allocation requests: the lines must total exactly 100%, each department must be active, and only
// people with finance.request may ask. Frozen projects refuse.
func TestCostAllocationRules(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	requests := "/v1/projects/" + id + "/cost-allocation-requests"
	allocations := "/v1/projects/" + id + "/cost-allocations"
	e.dir.PutDepartment(organization.Department{ID: "dept-z", OrgID: "org-a", Name: "Retired", Active: false})
	carol := e.token("carol", nil)
	line := func(cc, dept string, bp int) map[string]any {
		return map[string]any{"cost_center": cc, "department_id": dept, "basis_points": bp}
	}
	body := func(lines ...any) map[string]any { return map[string]any{"reason": "split", "lines": lines} }

	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-a1", 9999))), 422)
	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-a1", 5000), line("CC-1", "dept-a1", 5000))), 422)
	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-a1", 10001))), 422)
	e.must(e.do(carol, "POST", requests, body(line("", "dept-a1", 10000))), 422)
	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-z", 10000))), 422) // inactive department
	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-missing", 10000))), 404)
	e.must(e.do(carol, "POST", requests, map[string]any{"lines": []any{line("CC-1", "dept-a1", 10000)}}), 422)

	// a contributor reads nothing financial and requests nothing
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	erin := e.token("erin", nil)
	e.must(e.do(erin, "POST", requests, body(line("CC-1", "dept-a1", 10000))), 403)
	e.must(e.do(erin, "GET", allocations, nil), 403)
	// an unrelated user cannot even see the project
	e.must(e.do(e.token("dave", nil), "GET", allocations, nil), 404)

	// frozen projects refuse new requests
	e.must(e.write(e.token("approver", []string{"plm-approver"}), "POST", "/v1/projects/"+id+"/freeze", map[string]any{"reason": "audit"}), 200)
	e.must(e.do(carol, "POST", requests, body(line("CC-1", "dept-a1", 10000))), 423)
	// reads still work while frozen
	e.must(e.do(carol, "GET", allocations, nil), 200)
}

// The database refuses what the domain also refuses: lines that do not total 100% at commit,
// and any change to a recorded plan line or plan beyond closing it.
func TestFinanceDatabaseRules(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ctx := context.Background()
	plan := "00000000-0000-7000-8000-000000000001"
	line := "00000000-0000-7000-8000-000000000002"
	now := e.clock.Now()

	tx, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_cost_allocation_plans (id, project_id, valid_from, approval_ref, set_by, reason, created_at)
		VALUES ($1,$2,$3,'appr','u-carol','x',$3)`, plan, id, now); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_cost_allocations (id, plan_id, cost_center, organization_id, department_id, basis_points)
		VALUES ($1,$2,'CC-1','org-a','dept-a1',9999)`, line, plan); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("a plan totalling 9999 basis points must not commit")
	}

	tx, err = e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_cost_allocation_plans (id, project_id, valid_from, approval_ref, set_by, reason, created_at)
		VALUES ($1,$2,$3,'appr','u-carol','x',$3)`, plan, id, now); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_cost_allocations (id, plan_id, cost_center, organization_id, department_id, basis_points)
		VALUES ($1,$2,'CC-1','org-a','dept-a1',10000)`, line, plan); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("a plan totalling 10000 must commit: %v", err)
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_cost_allocations SET basis_points=1 WHERE id=$1`, line); err == nil {
		t.Fatal("a recorded allocation line must be immutable")
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_cost_allocation_plans SET reason='changed' WHERE id=$1`, plan); err == nil {
		t.Fatal("a plan may only record its end")
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_cost_allocation_plans SET valid_until=$2 WHERE id=$1`, plan, now); err != nil {
		t.Fatalf("closing a plan must be allowed: %v", err)
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_cost_allocation_plans SET valid_until=$2 WHERE id=$1`, plan, now.Add(time.Hour)); err == nil {
		t.Fatal("a plan's end can be recorded only once")
	}
}

// TestFinanceDatabaseBackstops covers the commit-time rules: a plan needs 1 to 50 lines
// totalling 10000 basis points, and a budget's currency and project never change.
func TestFinanceDatabaseBackstops(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ctx := context.Background()
	now := e.clock.Now()

	// commitPlan inserts one plan with one line per share, as ReplacePlan does, and returns the commit error.
	commitPlan := func(shares []int) error {
		return e.db.Do(ctx, func(ctx context.Context) error {
			q := e.db.Q(ctx)
			plan := kernel.NewID()
			if _, err := q.Exec(ctx, `INSERT INTO project_cost_allocation_plans (id, project_id, valid_from, approval_ref, set_by, reason, created_at)
				VALUES ($1,$2,$3,'appr','u-carol','x',$3)`, plan, id, now); err != nil {
				return err
			}
			for i, bp := range shares {
				if _, err := q.Exec(ctx, `INSERT INTO project_cost_allocations (id, plan_id, cost_center, organization_id, department_id, basis_points)
					VALUES ($1,$2,$3,'org-a','dept-a1',$4)`, kernel.NewID(), plan, fmt.Sprintf("CC-%d", i), bp); err != nil {
					return err
				}
			}
			return nil
		})
	}
	fiftyOne := make([]int, 51) // 50 x 196 + 200 = 10000, so only the line count is wrong
	for i := range fiftyOne {
		fiftyOne[i] = 196
	}
	fiftyOne[0] = 200

	cases := []struct {
		name       string
		shares     []int
		constraint string
	}{
		{"empty plan", nil, "project_cost_allocations_lines"},
		{"51 lines", fiftyOne, "project_cost_allocations_lines"},
		{"total 9999", []int{9999}, "project_cost_allocations_total"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := commitPlan(tc.shares)
			if got := kernel.CodeOf(err); got != kernel.CodeValidation {
				t.Fatalf("code = %q, want %q (err %v)", got, kernel.CodeValidation, err)
			}
			if !strings.Contains(err.Error(), tc.constraint) {
				t.Fatalf("error %q should name constraint %s", err, tc.constraint)
			}
		})
	}
	fifty := make([]int, 50)
	for i := range fifty {
		fifty[i] = 200
	}
	if err := commitPlan(fifty); err != nil {
		t.Fatalf("a plan with 50 lines totalling 10000 must commit: %v", err)
	}

	budget := kernel.NewID()
	other := newProject(e, e.token("alice", nil))
	if _, err := e.db.Pool.Exec(ctx, `INSERT INTO project_budgets (id, project_id, currency, version, created_at)
		VALUES ($1,$2,'EUR',1,$3)`, budget, id, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_budgets SET currency='USD' WHERE id=$1`, budget); err == nil {
		t.Fatal("a budget's currency must be immutable")
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_budgets SET project_id=$2 WHERE id=$1`, budget, other); err == nil {
		t.Fatal("a budget's project must be immutable")
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_budgets SET version=2 WHERE id=$1`, budget); err != nil {
		t.Fatalf("updating the version must be allowed: %v", err)
	}
}

// FIN-4: the database refuses a budget version whose currency differs from its budget's. The migration applies to
// a database that already holds a budget and its versions, and a second apply is a no-op.
func TestBudgetVersionCurrencyBackstop(t *testing.T) {
	ctx := context.Background()
	e := setupOn(t, freshDBFrom(t, migrationsBefore(t, "0008")))
	projectID := newProject(e, e.token("alice", nil))
	now := e.clock.Now()
	budget := kernel.NewID()
	insertVersion := func(no int, kind, currency string) error {
		_, err := e.db.Pool.Exec(ctx, `INSERT INTO project_budget_versions (budget_id, version_no, kind, amount_minor,
			currency, effective_from, approval_ref, reason, impact_assessment, created_at)
			VALUES ($1,$2,$3,100,$4,$5,'appr','r','i',$5)`, budget, no, kind, currency, now)
		return err
	}
	// rows written before the migration, which satisfy the rule
	if _, err := e.db.Pool.Exec(ctx, `INSERT INTO project_budgets (id, project_id, currency, version, created_at)
		VALUES ($1,$2,'EUR',1,$3)`, budget, projectID, now); err != nil {
		t.Fatal(err)
	}
	if err := insertVersion(1, "ORIGINAL", "EUR"); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// 0008 and every later migration apply (0009 added with SHR-1), so the count is not pinned.
	if n, err := database.Migrate(ctx, e.db, migrations.FS, log); err != nil || n < 1 {
		t.Fatalf("0008 must apply to existing budgets: %d %v", n, err)
	}
	if n, err := database.Migrate(ctx, e.db, migrations.FS, log); err != nil || n != 0 {
		t.Fatalf("a second apply must be a no-op: %d %v", n, err)
	}

	err := insertVersion(2, "REVISED", "USD")
	if err == nil || !strings.Contains(err.Error(), "project_budget_versions_budget_currency_fkey") {
		t.Fatalf("a version in another currency than its budget must be refused by the database, got %v", err)
	}
	if err := insertVersion(2, "REVISED", "EUR"); err != nil {
		t.Fatalf("a version in the budget's currency must be accepted: %v", err)
	}
}
