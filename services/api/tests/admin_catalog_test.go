package tests

import "testing"

// GOV-3: roles, classifications and project types are administered through the API.
// Every change is audited; system values cannot be removed.

func TestRoleAdministration(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	carol := e.token("carol", nil)
	id := newProject(e, e.token("alice", nil))

	// GET /v1/roles fills the catalog cache first: a change must be visible at once afterwards
	roles := func() map[string]any { return e.must(e.do(admin, "GET", "/v1/roles", nil), 200).body }
	if _, ok := roles()["reviewer_x"]; ok {
		t.Fatal("role must not exist before it is created")
	}
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "reviewer_x", "name": "Reviewer X",
		"permissions": []string{"project.read", "members.read"}, "external_allowed": false, "reason": "review desk"}), 201)
	if _, ok := roles()["reviewer_x"]; !ok {
		t.Fatal("created role must be visible at once (catalog cache invalidated)")
	}

	// the new role grants exactly its permissions: it can be given to a member
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-erin", "role": "reviewer_x",
		"reason": "desk"}), 201)
	e.must(e.do(e.token("erin", nil), "GET", "/v1/projects/"+id, nil), 200)

	// a member holds the role: it cannot be deleted
	e.must(e.do(admin, "DELETE", "/v1/admin/roles/reviewer_x", map[string]any{"reason": "clean up"}), 409)
	// the role cannot grant permissions that do not exist
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "bogus", "name": "Bogus",
		"permissions": []string{"project.teleport"}, "reason": "x"}), 422)
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "reviewer_x", "name": "Again",
		"permissions": []string{"project.read"}, "reason": "x"}), 409)
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "Not Valid", "name": "Bad",
		"permissions": []string{"project.read"}, "reason": "x"}), 422)

	// system roles are fixed platform definitions: neither changed nor deleted
	e.must(e.do(admin, "PUT", "/v1/admin/roles/contributor", map[string]any{"name": "Escalated",
		"permissions": []string{"project.read", "members.manage"}, "reason": "x"}), 403)
	e.must(e.do(admin, "DELETE", "/v1/admin/roles/contributor", map[string]any{"reason": "x"}), 403)

	// an unused configurable role can be changed and then deleted
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "scratch_role", "name": "Scratch",
		"permissions": []string{"project.read"}, "reason": "x"}), 201)
	e.must(e.do(admin, "PUT", "/v1/admin/roles/scratch_role", map[string]any{"name": "Scratch 2",
		"permissions": []string{"project.read", "history.read"}, "external_allowed": false, "reason": "widen"}), 200)
	e.must(e.do(admin, "DELETE", "/v1/admin/roles/scratch_role", map[string]any{"reason": "unused"}), 204)
	if _, ok := roles()["scratch_role"]; ok {
		t.Fatal("deleted role must leave the catalog")
	}

	// external-allowed roles carry only read permissions (T-28); internal roles may carry more
	ext := func(key string, perms []string) resp {
		return e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": key, "name": "Ext",
			"permissions": perms, "external_allowed": true, "reason": "external desk"})
	}
	e.must(ext("ext_manage", []string{"project.read", "members.manage"}), 422)
	e.must(ext("ext_govern", []string{"project.read", "governance.request"}), 422)
	e.must(ext("ext_read", []string{"project.read", "resources.read"}), 201)
	e.must(e.do(admin, "PUT", "/v1/admin/roles/ext_read", map[string]any{"name": "Ext",
		"permissions": []string{"project.read", "history.read"}, "external_allowed": true, "reason": "widen"}), 422)
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "internal_mgr", "name": "Internal",
		"permissions": []string{"members.manage"}, "external_allowed": false, "reason": "internal"}), 201)

	// non-administrators cannot change the catalog
	e.must(e.do(carol, "POST", "/v1/admin/roles", map[string]any{"key": "x_role", "name": "X",
		"permissions": []string{"project.read"}, "reason": "x"}), 403)
}

func TestClassificationAndProjectTypeCatalogs(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	alice := e.token("alice", nil)

	list := func(path string) []any { return e.must(e.do(admin, "GET", path, nil), 200).body["items"].([]any) }
	if n := len(list("/v1/admin/classifications")); n != 4 {
		t.Fatalf("the four seeded classifications, got %d", n)
	}
	if n := len(list("/v1/admin/project-types")); n < 1 {
		t.Fatal("GENERAL is seeded")
	}

	create := func(classification string) resp {
		return e.do(alice, "POST", "/v1/projects", map[string]any{"name": "Atlas", "objective": "map things",
			"justification": "needed", "classification": classification, "owner_organization_id": "org-a",
			"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"})
	}

	// an unknown classification is refused; an added one works until it is deactivated
	e.must(create("TOP"), 422)
	e.must(e.do(admin, "POST", "/v1/admin/classifications", map[string]any{"key": "SENSITIVE", "name": "Sensitive",
		"active": true, "reason": "owner taxonomy placeholder"}), 201)
	e.must(create("SENSITIVE"), 201)
	e.must(e.do(admin, "PUT", "/v1/admin/classifications/SENSITIVE", map[string]any{"name": "Sensitive",
		"active": false, "reason": "retired"}), 200)
	e.must(create("SENSITIVE"), 422)

	// the seeded RESTRICTED value keeps its key and cannot be deactivated
	e.must(e.do(admin, "PUT", "/v1/admin/classifications/RESTRICTED", map[string]any{"name": "Restricted",
		"active": false, "reason": "x"}), 422)
	e.must(e.do(admin, "PUT", "/v1/admin/classifications/RESTRICTED", map[string]any{"name": "Restricted (legal)",
		"active": true, "reason": "rename"}), 200)

	// project types: an active type is accepted on create and on update; an unknown one is refused
	e.must(e.do(admin, "POST", "/v1/admin/project-types", map[string]any{"key": "RESEARCH", "name": "Research",
		"active": true, "reason": "catalog"}), 201)
	created := e.must(e.do(alice, "POST", "/v1/projects", map[string]any{"name": "Atlas", "objective": "o",
		"justification": "j", "classification": "INTERNAL", "type": "research", "owner_organization_id": "org-a",
		"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"}), 201)
	if created.body["type"] != "RESEARCH" {
		t.Fatalf("type is normalized to its key: %v", created.body["type"])
	}
	e.must(create("INTERNAL"), 201) // no type: GENERAL
	e.must(e.do(alice, "POST", "/v1/projects", map[string]any{"name": "Atlas", "objective": "o",
		"justification": "j", "classification": "INTERNAL", "type": "UNKNOWN", "owner_organization_id": "org-a",
		"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"}), 422)
	id := created.body["id"].(string)
	carol := e.token("carol", nil)
	e.must(e.write(carol, "PATCH", "/v1/projects/"+id, map[string]any{"type": "UNKNOWN"}), 422)
	e.must(e.write(carol, "PATCH", "/v1/projects/"+id, map[string]any{"type": "GENERAL"}), 200)

	// non-administrators cannot change the catalogs
	e.must(e.do(alice, "POST", "/v1/admin/classifications", map[string]any{"key": "OTHER", "name": "Other",
		"active": true, "reason": "x"}), 403)
	e.must(e.do(alice, "PUT", "/v1/admin/project-types/GENERAL", map[string]any{"name": "General",
		"active": false, "reason": "x"}), 403)
	// the GENERAL default is a system value and stays active
	e.must(e.do(admin, "PUT", "/v1/admin/project-types/GENERAL", map[string]any{"name": "General",
		"active": false, "reason": "x"}), 422)
}

func TestAdministrationIsAudited(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	e.must(e.do(admin, "POST", "/v1/admin/project-types", map[string]any{"key": "AUDITED", "name": "Audited",
		"active": true, "reason": "audit check"}), 201)
	e.must(e.do(admin, "PUT", "/v1/admin/approval-policies/project.close", map[string]any{
		"steps": []map[string]any{{"role": "plm-approver", "quorum": 1}}, "reason": "audit check"}), 200)

	var n int
	if err := e.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM admin_audit WHERE target IN ('project_types:AUDITED', 'project.close')
		AND reason = 'audit check' AND actor->>'user_id' = 'u-bob'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("want two audit entries with the admin as actor, got %d (%v)", n, err)
	}
	// the audit log is append-only
	if _, err := e.db.Pool.Exec(t.Context(), `UPDATE admin_audit SET reason = 'changed'`); err == nil {
		t.Fatal("admin_audit must refuse updates")
	}
}
