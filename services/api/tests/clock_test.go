package tests

import (
	"context"
	"testing"
	"time"
)

// PLT-1: list filters and reconciliation read business time from the injected
// clock. Advancing that clock expires a membership and a participation without
// waiting on real time, and the database clock is not consulted.
func TestExpiryFollowsInjectedClock(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	carol := e.token("carol", nil) // manager
	id := newProject(e, alice)
	until := e.clock.Now().Add(time.Hour).Format(time.RFC3339Nano)

	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor",
		"valid_until": until}), 201)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/departments", map[string]any{"department_id": "dept-a2",
		"purpose": "build", "valid_until": until}), 201)

	count := func(tok, query string) int {
		t.Helper()
		items := e.must(e.do(tok, "GET", "/v1/projects"+query, nil), 200).body["items"].([]any)
		return len(items)
	}
	auditor := e.token("auditor", []string{"plm-auditor"})
	erin := e.token("erin", nil)
	if n := count(erin, ""); n != 1 {
		t.Fatalf("active membership: erin must see the project, got %d", n)
	}
	if n := count(auditor, "?department_id=dept-a2"); n != 1 {
		t.Fatalf("active participation: department filter must match, got %d", n)
	}
	if n, err := e.app.Reconcile(context.Background()); err != nil || n.Drift != 0 {
		t.Fatalf("reconcile while valid: %+v %v", n, err)
	}

	// dissolve the participating department while the participation is still valid
	e.dir.DissolveDepartment("dept-a2")
	if n, err := e.app.Reconcile(context.Background()); err != nil || n.Drift != 1 {
		t.Fatalf("dissolved participating department must drift while valid: %+v %v", n, err)
	}

	// advance the injected clock past valid_until; no real time passes
	e.clock.Advance(2 * time.Hour)
	// tokens carry the clock's exp, so mint new ones after advancing
	erin = e.token("erin", nil)
	auditor = e.token("auditor", []string{"plm-auditor"})
	if n := count(erin, ""); n != 0 {
		t.Fatalf("expired membership must hide the project from erin, got %d", n)
	}
	if n := count(auditor, "?department_id=dept-a2"); n != 0 {
		t.Fatalf("expired participation must not match the department filter, got %d", n)
	}
	if n, err := e.app.Reconcile(context.Background()); err != nil || n.Drift != 0 {
		t.Fatalf("expired participation must not be reconciled: %+v %v", n, err)
	}
}

// List binds the clock only when a clause that uses it is present: an auditor
// listing with no filters, and a combined visibility and department filter.
func TestListBindsOnlyUsedParameters(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	carol := e.token("carol", nil)
	id := newProject(e, alice)
	until := e.clock.Now().Add(time.Hour).Format(time.RFC3339Nano)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "contributor",
		"valid_until": until}), 201)
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/departments", map[string]any{"department_id": "dept-a2",
		"purpose": "build", "valid_until": until}), 201)

	auditor := e.token("auditor", []string{"plm-auditor"})
	e.must(e.do(auditor, "GET", "/v1/projects", nil), 200)
	erin := e.token("erin", nil)
	items := e.must(e.do(erin, "GET", "/v1/projects?department_id=dept-a2", nil), 200).body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("visibility and department filters combined: want 1, got %d", len(items))
	}
}
