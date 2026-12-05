package tests

import (
	"fmt"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// SEC-18: a directory search needs at least three characters once surrounding spaces are removed.
func TestDirectorySearchNeedsThreeCharacters(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	for _, q := range []string{"", "al", "%20%20al%20%20", "%20%20a%20"} {
		r := e.do(alice, "GET", "/v1/directory/users?q="+q, nil)
		if r.status != 422 {
			t.Fatalf("q=%q: want 422, got %d %v", q, r.status, r.body)
		}
	}
	e.must(e.do(alice, "GET", "/v1/directory/users?q=alice", nil), 200)
}

// SEC-18: a search returns no e-mail address, and does not match on one either.
func TestDirectorySearchReturnsNoMail(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	r := e.must(e.do(alice, "GET", "/v1/directory/users?q=alice", nil), 200)
	items := r.body["items"].([]any)
	if len(items) == 0 {
		t.Fatal("the search must find alice")
	}
	for _, it := range items {
		if _, ok := it.(map[string]any)["email"]; ok {
			t.Fatalf("a search result carries an email: %v", it)
		}
	}
}

// SEC-18: a search returns at most 20 people, however many match.
func TestDirectorySearchIsCapped(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	for i := 0; i < 25; i++ {
		name := fmt.Sprintf("bulk%02d", i)
		e.dir.Users[kernel.ExternalRef("u-"+name)] = organization.User{ID: kernel.ExternalRef("u-" + name), Username: name,
			DisplayName: "Bulk Person", Relationship: "INTERNAL", Active: true, OrgID: "org-a", DepartmentID: "dept-a1"}
	}
	r := e.must(e.do(alice, "GET", "/v1/directory/users?q=bulk", nil), 200)
	if n := len(r.body["items"].([]any)); n != 20 {
		t.Fatalf("want 20 results, got %d", n)
	}
}

// SEC-18: an INTERNAL caller sees every organization and department; an external caller sees only their own
// organization, and another organization is not found, the same as an unknown one.
func TestDirectoryOrgAndDeptListsFollowTheCaller(t *testing.T) {
	e := setup(t)
	e.dir.Users["u-extA"] = organization.User{ID: "u-extA", Username: "exta", DisplayName: "Ext A", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-a"}
	internal := e.token("alice", nil)
	external := e.token("exta", nil)

	orgIDs := func(tok string) []any {
		t.Helper()
		r := e.must(e.do(tok, "GET", "/v1/directory/organizations", nil), 200)
		var ids []any
		for _, it := range r.body["items"].([]any) {
			ids = append(ids, it.(map[string]any)["id"])
		}
		return ids
	}
	if got := orgIDs(internal); len(got) != 2 {
		t.Fatalf("internal caller: want every organization, got %v", got)
	}
	if got := orgIDs(external); len(got) != 1 || got[0] != "org-a" {
		t.Fatalf("external caller: want only org-a, got %v", got)
	}

	e.must(e.do(internal, "GET", "/v1/directory/organizations/org-b/departments", nil), 200)
	e.must(e.do(external, "GET", "/v1/directory/organizations/org-a/departments", nil), 200)
	other := e.do(external, "GET", "/v1/directory/organizations/org-b/departments", nil)
	unknown := e.do(external, "GET", "/v1/directory/organizations/org-zzz/departments", nil)
	if other.status != 404 || unknown.status != 404 || errMessage(other) != errMessage(unknown) {
		t.Fatalf("another organization must look like an unknown one: %d %v, %d %v", other.status, other.body,
			unknown.status, unknown.body)
	}
}
