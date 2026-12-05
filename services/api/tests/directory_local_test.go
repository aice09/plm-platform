package tests

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	oapp "github.com/aice09/plm-platform/services/api/internal/organization/application"
)

// ORG-5 (ADR-0021): local administration of organizations, departments and users.

// switchSource sets the stored directory source; the cutover gate rechecks within 30 s. A switch to local needs
// the administrator in the tables (ORG-5), so a sync runs first, while the deploy-time source is still the source.
func switchSource(t *testing.T, e *env, mode string) {
	t.Helper()
	admin := e.token("alice", []string{"plm-admin"})
	body := map[string]any{"mode": mode, "reason": "test source switch"}
	if mode == "ldap" {
		body = ldapBody(t, closedLDAPURL(t), bindSecret)
	} else if run, err := e.app.DirectorySync.Run(context.Background()); err != nil || run.Status != oapp.StatusSucceeded {
		t.Fatalf("sync before the switch: %+v %v", run, err)
	}
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", body), 200)
	e.clock.Advance(30 * time.Second)
}

// TestLocalDirectoryAdministration covers the happy path, the refusals of a non-admin, the validation rules and
// the effects on reads: a user made here is read through the directory, and the existing owner feature takes it.
func TestLocalDirectoryAdministration(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	auditor := e.token("auditor", []string{"plm-auditor"})
	plain := e.token("bob", nil)
	org := map[string]any{"name": "Gamma", "reason": "new organization"}

	// No source row: local administration needs an explicit switch to local mode.
	e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", org), 409)
	switchSource(t, e, "local")

	e.must(e.do(plain, "POST", "/v1/admin/directory/organizations", org), 403)
	e.must(e.do(auditor, "PUT", "/v1/admin/directory/organizations/org-a", map[string]any{"name": "x", "active": true, "reason": "r"}), 403)
	e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "  ", "reason": "r"}), 422)
	e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "Gamma"}), 422)

	gamma := e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "  Gamma  ", "reason": "new organization"}), 201)
	orgID := gamma.body["id"].(string)
	if gamma.body["name"] != "Gamma" || gamma.body["active"] != true {
		t.Fatalf("created organization: %v", gamma.body)
	}
	lab := e.must(e.do(admin, "POST", "/v1/admin/directory/departments", map[string]any{"organization_id": orgID, "name": "Labs", "reason": "new department"}), 201)
	deptID := lab.body["id"].(string)
	// A department of an unknown or inactive organization is refused (422).
	e.must(e.do(admin, "POST", "/v1/admin/directory/departments", map[string]any{"organization_id": "no-such-org", "name": "X", "reason": "r"}), 422)

	gina := e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "gina", "display_name": "Gina Ruiz",
		"department_id": deptID, "relationship": "INTERNAL", "reason": "new hire"}), 201)
	ginaID := gina.body["id"].(string)
	if gina.body["organization_id"] != orgID {
		t.Fatalf("the user's organization follows the department: %v", gina.body)
	}
	e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "Gina", "display_name": "x",
		"department_id": deptID, "relationship": "INTERNAL", "reason": "r"}), 422) // not in the username pattern
	e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "hal", "display_name": "Hal",
		"department_id": deptID, "relationship": "BOSS", "reason": "r"}), 422)
	e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "gina", "display_name": "Again",
		"department_id": deptID, "relationship": "INTERNAL", "reason": "r"}), 409)

	// The new user is read through the directory once the gate rechecked (it answered from the source before).
	alice := e.token("alice", nil)
	if got := e.must(e.do(alice, "GET", "/v1/directory/users/"+ginaID, nil), 200); got.body["display_name"] != "Gina Ruiz" {
		t.Fatalf("GET user: %v", got.body)
	}
	found := e.must(e.do(alice, "GET", "/v1/directory/users?q=gina", nil), 200)
	if items, _ := found.body["items"].([]any); len(items) != 1 {
		t.Fatalf("search: %v", found.body)
	}

	// Existing features take the user: an owner of the organization.
	e.must(e.do(admin, "PUT", "/v1/admin/organizations/"+orgID+"/owner", map[string]any{"user_id": ginaID, "reason": "org owner"}), 200)

	// Lists show inactive rows too, for an auditor, and not for a plain user.
	e.must(e.do(plain, "GET", "/v1/admin/directory/users", nil), 403)
	list := e.must(e.do(auditor, "GET", "/v1/admin/directory/users", nil), 200)
	if list.header.Get("Cache-Control") != "no-store" || list.body["truncated"] != false {
		t.Fatalf("list headers or truncated flag: %v %v", list.header, list.body)
	}

	// Every change is audited with its reason and the before and after state.
	if n := rowCount(t, e, "SELECT count(*) FROM admin_audit WHERE action = 'directory_user.create' AND reason = 'new hire'"); n != 1 {
		t.Fatalf("create audit rows: %d", n)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM admin_audit WHERE action = 'directory_organization.create' AND after_state->>'name' = 'Gamma'"); n != 1 {
		t.Fatalf("organization create audit rows: %d", n)
	}
}

// Deactivation: nothing is deleted, a deactivated user reads inactive and is refused by a feature that needs an
// active user, a username is never reused, and a parent with active children is not deactivated.
func TestLocalDirectoryDeactivationAndUsernames(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	switchSource(t, e, "local")
	org := e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "Gamma", "reason": "r"}), 201)
	orgID := org.body["id"].(string)
	// The flag is required: an update without it must not deactivate the organization.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/organizations/"+orgID, map[string]any{"name": "Gamma", "reason": "r"}), 422)
	dept := e.must(e.do(admin, "POST", "/v1/admin/directory/departments", map[string]any{"organization_id": orgID, "name": "Labs", "reason": "r"}), 201)
	deptID := dept.body["id"].(string)
	gina := e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "gina", "display_name": "Gina",
		"department_id": deptID, "relationship": "INTERNAL", "reason": "r"}), 201)
	ginaID := gina.body["id"].(string)
	alice := e.token("alice", nil)

	// Parents with active children are refused until those are deactivated first.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/departments/"+deptID, map[string]any{"organization_id": orgID, "name": "Labs", "active": false, "reason": "r"}), 409)
	e.must(e.do(admin, "PUT", "/v1/admin/directory/organizations/"+orgID, map[string]any{"name": "Gamma", "active": false, "reason": "r"}), 409)

	// Deactivate the user: the row stays, reads inactive, and the owner feature refuses it.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/users/"+ginaID, map[string]any{"display_name": "Gina", "department_id": deptID,
		"relationship": "INTERNAL", "active": false, "reason": "left the company"}), 200)
	if got := e.must(e.do(alice, "GET", "/v1/directory/users/"+ginaID, nil), 200); got.body["active"] != false {
		t.Fatalf("deactivated user reads: %v", got.body)
	}
	e.must(e.do(admin, "PUT", "/v1/admin/organizations/"+orgID+"/owner", map[string]any{"user_id": ginaID, "reason": "owner"}), 422)

	// The username is still held by the inactive row: a new entry cannot take it.
	e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "gina", "display_name": "Other",
		"department_id": deptID, "relationship": "INTERNAL", "reason": "r"}), 409)

	// The inactive department and organization can now be deactivated; the username stays unique.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/departments/"+deptID, map[string]any{"organization_id": orgID, "name": "Labs", "active": false, "reason": "r"}), 200)
	e.must(e.do(admin, "PUT", "/v1/admin/directory/organizations/"+orgID, map[string]any{"name": "Gamma", "active": false, "reason": "r"}), 200)
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = '"+ginaID+"'"); n != 1 {
		t.Fatalf("a deactivated user was deleted (%d rows)", n)
	}
	// A department of an inactive organization cannot be made active.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/departments/"+deptID, map[string]any{"organization_id": orgID, "name": "Labs", "active": true, "reason": "r"}), 422)
}

// A department moved to another organization moves its users with it, in the same change.
func TestLocalDirectoryMovesDepartmentUsers(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	switchSource(t, e, "local")
	a := e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "Alpha", "reason": "r"}), 201)
	b := e.must(e.do(admin, "POST", "/v1/admin/directory/organizations", map[string]any{"name": "Beta", "reason": "r"}), 201)
	dept := e.must(e.do(admin, "POST", "/v1/admin/directory/departments", map[string]any{"organization_id": a.body["id"], "name": "Labs", "reason": "r"}), 201)
	u := e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "moe", "display_name": "Moe",
		"department_id": dept.body["id"], "relationship": "EXTERNAL", "reason": "r"}), 201)

	e.must(e.do(admin, "PUT", "/v1/admin/directory/departments/"+dept.body["id"].(string),
		map[string]any{"organization_id": b.body["id"], "name": "Labs", "active": true, "reason": "move"}), 200)
	if n := rowCount(t, e, fmt.Sprintf("SELECT count(*) FROM directory_users WHERE id = '%s' AND organization_id = '%s'",
		u.body["id"], b.body["id"])); n != 1 {
		t.Fatal("the department's user did not move with it")
	}
}

// In ldap mode the tables are the synced copy: every change is refused with 409, and the lists still answer.
func TestLocalDirectoryRefusedInLDAPMode(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	auditor := e.token("auditor", []string{"plm-auditor"})
	e.app.ConnectSecrets(keyring(t, keyString(t, "k1"), ""))
	switchSource(t, e, "ldap")

	type change struct {
		method, path string
		body         any
	}
	refused := []change{
		{"POST", "/v1/admin/directory/organizations", map[string]any{"name": "Gamma", "reason": "r"}},
		{"PUT", "/v1/admin/directory/organizations/org-a", map[string]any{"name": "Alpha", "active": true, "reason": "r"}},
		{"POST", "/v1/admin/directory/departments", map[string]any{"organization_id": "org-a", "name": "X", "reason": "r"}},
		{"PUT", "/v1/admin/directory/departments/dept-a1", map[string]any{"organization_id": "org-a", "name": "R&D", "active": true, "reason": "r"}},
		{"POST", "/v1/admin/directory/users", map[string]any{"username": "zed", "display_name": "Zed", "department_id": "dept-a1",
			"relationship": "INTERNAL", "reason": "r"}},
		{"PUT", "/v1/admin/directory/users/u-bob", map[string]any{"display_name": "Bob", "department_id": "dept-a1",
			"relationship": "INTERNAL", "active": true, "reason": "r"}},
	}
	for _, c := range refused {
		r := e.must(e.do(admin, c.method, c.path, c.body), 409)
		if !strings.Contains(fmt.Sprint(r.body), "synced from LDAP") {
			t.Fatalf("%s %s: %v", c.method, c.path, r.body)
		}
	}
	e.must(e.do(auditor, "GET", "/v1/admin/directory/organizations", nil), 200)
	if n := rowCount(t, e, "SELECT count(*) FROM admin_audit WHERE action LIKE 'directory_%' AND action <> 'directory_source.set'"); n != 0 {
		t.Fatalf("refused changes were audited: %d", n)
	}
}

// In local mode the tables answer: a change in the source after the synced copy is not read.
func TestLocalModeCutoverReadsTables(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	switchSource(t, e, "local")
	bob := e.dir.Users["u-bob"]
	bob.DisplayName = "Robert Source"
	e.dir.Users["u-bob"] = bob
	if got := e.must(e.do(alice, "GET", "/v1/directory/users/u-bob", nil), 200); got.body["display_name"] != "bob" {
		t.Fatalf("local mode must read the tables, not the source: %v", got.body)
	}
}

// A switch to local needs the administrator as an active row of the tables. On a never-synced install the switch is
// refused, so nothing is locked out; after a sync it is accepted.
func TestLocalSwitchNeedsTheAdministratorInTheTables(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", map[string]any{"mode": "local", "reason": "r"}), 409)
	if n := rowCount(t, e, "SELECT count(*) FROM directory_source"); n != 0 {
		t.Fatalf("a refused switch stored a source (%d rows)", n)
	}
	if run, err := e.app.DirectorySync.Run(context.Background()); err != nil || run.Status != oapp.StatusSucceeded {
		t.Fatalf("sync: %+v %v", run, err)
	}
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", map[string]any{"mode": "local", "reason": "r"}), 200)
}

// A sync whose read began before the switch to local must not write: its write re-checks the mode under the
// source lock, so a user created in local mode is not deactivated by a stale snapshot.
func TestSyncWriteAfterSwitchToLocalIsRefused(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	switchSource(t, e, "local")
	admin := e.token("alice", []string{"plm-admin"})
	hank := e.must(e.do(admin, "POST", "/v1/admin/directory/users", map[string]any{"username": "hank", "display_name": "Hank",
		"department_id": "dept-a1", "relationship": "INTERNAL", "reason": "new hire"}), 201).body["id"].(string)
	// a run that read the deploy-time source (it does not hold hank) reaches its write after the switch
	stale := &oapp.SyncService{Store: e.app.DirectorySyncStore, Source: e.dir, Clock: e.clock}
	if r, err := stale.Run(ctx); err != nil || r.Status != oapp.StatusFailed {
		t.Fatalf("a stale run must fail: %+v %v", r, err)
	}
	if n := rowCount(t, e, fmt.Sprintf("SELECT count(*) FROM directory_users WHERE id = '%s' AND active", hank)); n != 1 {
		t.Fatal("a user created in local mode must stay active")
	}
}

// An administrator cannot deactivate their own entry: in local mode nothing could reactivate it. Another
// administrator can. The audited reason is stored trimmed.
func TestLocalDirectoryRefusesSelfDeactivation(t *testing.T) {
	e := setup(t)
	switchSource(t, e, "local")
	alice := e.token("alice", []string{"plm-admin"})
	self := map[string]any{"display_name": "alice", "department_id": "dept-a1", "relationship": "INTERNAL", "active": false,
		"reason": "  leaving  "}
	e.must(e.do(alice, "PUT", "/v1/admin/directory/users/u-alice", self), 409)
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = 'u-alice' AND active"); n != 1 {
		t.Fatal("a refused self-deactivation must leave the entry active")
	}
	bob := e.token("bob", []string{"plm-admin"})
	e.must(e.do(bob, "PUT", "/v1/admin/directory/users/u-alice", self), 200)
	if n := rowCount(t, e, "SELECT count(*) FROM admin_audit WHERE action = 'directory_user.update' AND reason = 'leaving'"); n != 1 {
		t.Fatal("the audited reason must be stored trimmed")
	}
}

// Two administrators deactivating each other at once: the second write re-reads its actor under the source lock
// and is refused once the first has committed, so one active administrator remains.
func TestLocalDirectoryMutualDeactivationLeavesOneAdmin(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	switchSource(t, e, "local")
	bob := e.token("bob", []string{"plm-admin"})
	off := func(name string) map[string]any {
		return map[string]any{"display_name": name, "department_id": "dept-a1", "relationship": "INTERNAL", "active": false, "reason": "r"}
	}
	e.must(e.do(bob, "PUT", "/v1/admin/directory/users/u-alice", off("alice")), 200)
	// alice's request was authenticated before bob's write committed: her subject still reads active
	stale := identity.Subject{UserID: "u-alice", Active: true, PlatformRoles: []string{identity.RolePlatformAdmin}}
	in := oapp.UserInput{DisplayName: "bob", DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: false}
	if _, err := e.app.DirectoryLocal.UpdateUser(ctx, stale, "u-bob", in, "r"); kernel.CodeOf(err) != kernel.CodeForbidden {
		t.Fatalf("a deactivated administrator must not deactivate another: %v", err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = 'u-bob' AND active"); n != 1 {
		t.Fatal("bob must stay active")
	}
}
