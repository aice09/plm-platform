package tests

import "testing"

// GET /v1/directory/users/{id} follows the search rules (SEC-18): internal callers only, no email address.
func TestDirectoryUserByID(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	r := e.must(e.do(alice, "GET", "/v1/directory/users/u-bob", nil), 200)
	if r.body["id"] != "u-bob" || r.body["username"] != "bob" {
		t.Fatalf("wrong user: %v", r.body)
	}
	if _, ok := r.body["email"]; ok {
		t.Fatalf("a user carries an email: %v", r.body)
	}
	e.must(e.do(alice, "GET", "/v1/directory/users/u-nobody", nil), 404)
}

func TestDirectoryUserByIDRefusesExternalCallers(t *testing.T) {
	e := setup(t)
	ext := e.token("ext", nil)
	e.must(e.do(ext, "GET", "/v1/directory/users/u-bob", nil), 403)
	e.must(e.do(ext, "GET", "/v1/directory/users/u-nobody", nil), 403)
}
