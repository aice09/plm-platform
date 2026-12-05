package tests

import (
	"context"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// ADR-0020 step 1: administrators record an owner per organization. Every change is audited with its
// before and after state. The owner decides cross-organization joins (SEC-9, sec9_owner_decides_test.go).

func TestOrgOwnerAdministration(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	carol := e.token("carol", nil)
	ownerPath := "/v1/admin/organizations/org-a/owner"

	// only administrators read or change an owner
	e.must(e.do(carol, "GET", ownerPath, nil), 403)
	e.must(e.do(carol, "PUT", ownerPath, map[string]any{"user_id": "u-alice", "reason": "x"}), 403)
	e.must(e.do(carol, "DELETE", ownerPath, map[string]any{"reason": "x"}), 403)

	// no owner until one is set
	e.must(e.do(admin, "GET", ownerPath, nil), 404)
	e.must(e.do(admin, "DELETE", ownerPath, map[string]any{"reason": "x"}), 404)

	// a change needs a reason and a user
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-alice"}), 422)
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-alice", "reason": ""}), 422)
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"reason": "x"}), 422)
	e.must(e.do(admin, "DELETE", ownerPath, nil), 422)

	// the user must be an active member of this organization; the organization must exist
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-ext", "reason": "x"}), 422)
	e.dir.Users["u-ivan"] = organization.User{ID: "u-ivan", Username: "ivan", OrgID: "org-a", Relationship: "INTERNAL", Active: false}
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-ivan", "reason": "x"}), 422)
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-nobody", "reason": "x"}), 404)
	e.must(e.do(admin, "PUT", "/v1/admin/organizations/org-zz/owner", map[string]any{"user_id": "u-alice", "reason": "x"}), 404)

	// set, read back, then replace: each change is audited with before and after
	set := e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-alice", "reason": "org-a steward"}), 200)
	if set.body["user_id"] != "u-alice" || set.body["reason"] != "org-a steward" {
		t.Fatalf("set: %v", set.body)
	}
	got := e.must(e.do(admin, "GET", ownerPath, nil), 200)
	if got.body["user_id"] != "u-alice" || got.body["organization_id"] != "org-a" {
		t.Fatalf("get: %v", got.body)
	}
	e.must(e.do(admin, "PUT", ownerPath, map[string]any{"user_id": "u-dave", "reason": "handover"}), 200)
	if owner := e.must(e.do(admin, "GET", ownerPath, nil), 200).body["user_id"]; owner != "u-dave" {
		t.Fatalf("replaced owner: %v", owner)
	}

	// clear: the owner row goes, the history stays in admin_audit
	e.must(e.do(admin, "DELETE", ownerPath, map[string]any{"reason": "dave leaves"}), 204)
	e.must(e.do(admin, "GET", ownerPath, nil), 404)
	e.must(e.do(admin, "DELETE", ownerPath, map[string]any{"reason": "again"}), 404)

	type row struct{ action, before, after, actor, reason string }
	rows, err := e.db.Pool.Query(context.Background(), `SELECT action, COALESCE(before_state->>'user_id',''),
		COALESCE(after_state->>'user_id',''), actor->>'user_id', reason FROM admin_audit
		WHERE target='org-a' AND action LIKE 'org_owner.%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var audit []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.action, &r.before, &r.after, &r.actor, &r.reason); err != nil {
			t.Fatal(err)
		}
		audit = append(audit, r)
	}
	want := []row{
		{"org_owner.set", "", "u-alice", "u-bob", "org-a steward"},
		{"org_owner.set", "u-alice", "u-dave", "u-bob", "handover"},
		{"org_owner.clear", "u-dave", "", "u-bob", "dave leaves"},
	}
	if len(audit) != len(want) {
		t.Fatalf("audit rows: got %v, want %v", audit, want)
	}
	for i := range want {
		if audit[i] != want[i] {
			t.Errorf("audit row %d: got %+v, want %+v", i, audit[i], want[i])
		}
	}
}

func TestOrgOwnerActiveOwner(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	ctx := context.Background()
	active := func(org kernel.ExternalRef) bool {
		t.Helper()
		_, ok, err := e.app.Owners.ActiveOwner(ctx, org)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if active("org-a") {
		t.Fatal("no owner is recorded: nothing is active")
	}
	e.must(e.do(admin, "PUT", "/v1/admin/organizations/org-a/owner", map[string]any{"user_id": "u-alice", "reason": "steward"}), 200)
	if !active("org-a") {
		t.Fatal("an active owner of the organization must count")
	}

	// an inactive owner counts as none
	alice := e.dir.Users["u-alice"]
	alice.Active = false
	e.dir.Users["u-alice"] = alice
	if active("org-a") {
		t.Fatal("an inactive owner must count as none")
	}
	alice.Active = true
	e.dir.Users["u-alice"] = alice

	// an owner who has left the organization counts as none
	alice.OrgID = "org-b"
	e.dir.Users["u-alice"] = alice
	if active("org-a") {
		t.Fatal("an owner who left the organization must count as none")
	}
	alice.OrgID = "org-a"
	e.dir.Users["u-alice"] = alice

	// a dissolved organization counts as none
	org := e.dir.Orgs["org-a"]
	org.Active = false
	e.dir.Orgs["org-a"] = org
	if active("org-a") {
		t.Fatal("an inactive organization must count as none")
	}
}
