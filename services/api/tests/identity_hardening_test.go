package tests

import (
	"context"
	"slices"
	"testing"

	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
)

// SEC-14: a linked login maps only by its stable (issuer, sub); the username in the token is not consulted.
func TestLinkedLoginIgnoresUsernameChanges(t *testing.T) {
	e := setup(t)
	e.must(e.do(e.token("bob", nil), "GET", "/v1/me", nil), 200) // first link: kc-bob -> u-bob
	renamed := e.token("bob", nil, func(c map[string]any) { c["preferred_username"] = "alice" })
	r := e.must(e.do(renamed, "GET", "/v1/me", nil), 200)
	if r.body["user_id"] != "u-bob" {
		t.Fatalf("a renamed token mapped to %v; the stored link must win", r.body["user_id"])
	}
}

// SEC-14: a new Keycloak account reusing a linked directory username is refused (threat T-11).
func TestSecondLoginCannotInheritALinkedAccount(t *testing.T) {
	e := setup(t)
	e.must(e.do(e.token("bob", nil), "GET", "/v1/me", nil), 200)
	impostor := e.token("bob", nil, func(c map[string]any) { c["sub"] = "kc-bob-new" })
	e.must(e.do(impostor, "GET", "/v1/me", nil), 403)
	var links int
	_ = e.db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM identity_links WHERE talaan_user_id='u-bob'").Scan(&links)
	if links != 1 {
		t.Fatalf("u-bob has %d links, want 1", links)
	}
}

// SEC-14: the trusted claim cannot move a login that is already linked (threat T-12).
func TestTrustedClaimCannotMoveALinkedLogin(t *testing.T) {
	e := setup(t)
	e.must(e.do(e.token("bob", nil), "GET", "/v1/me", nil), 200)
	moved := e.token("bob", nil, func(c map[string]any) { c["talaan_user"] = "u-carol" })
	e.must(e.do(moved, "GET", "/v1/me", nil), 403)
	e.must(e.do(e.token("bob", nil), "GET", "/v1/me", nil), 200) // the stored link still stands
}

// SEC-14: a first link may use the trusted claim, and then the claim names the directory account.
func TestTrustedClaimLinksAFirstLogin(t *testing.T) {
	e := setup(t)
	tok := e.token("not-in-directory", nil, func(c map[string]any) {
		c["sub"] = "kc-erin-2"
		c["talaan_user"] = "u-erin"
	})
	r := e.must(e.do(tok, "GET", "/v1/me", nil), 200)
	if r.body["user_id"] != "u-erin" {
		t.Fatalf("first link by claim mapped to %v", r.body["user_id"])
	}
}

// SEC-14: only the platform roles on the allowlist are honoured from the token.
func TestPlatformRolesComeFromAnAllowlist(t *testing.T) {
	e := setup(t)
	tok := e.token("alice", []string{"plm-admin", "plm-security", "plm-root", "plm-sharing", "offline_access"})
	r := e.must(e.do(tok, "GET", "/v1/me", nil), 200)
	roles, _ := r.body["platform_roles"].([]any)
	if len(roles) != 2 || roles[0] != "plm-admin" || roles[1] != "plm-security" {
		t.Fatalf("platform_roles = %v, want [plm-admin plm-security]", roles)
	}
}

// SEC-14: every role the approval policy can name is on the allowlist, so the two lists cannot drift.
func TestDecisionRolesAreKnownPlatformRoles(t *testing.T) {
	for _, r := range gdomain.DecisionRoles {
		if !slices.Contains(identity.KnownPlatformRoles, r) {
			t.Fatalf("decision role %q is not a known platform role", r)
		}
	}
}

// SEC-14: relationship and organization are read from the directory, never from token claims.
func TestRelationshipIsLockedToTheDirectory(t *testing.T) {
	e := setup(t)
	tok := e.token("alice", nil, func(c map[string]any) {
		c["relationship"] = "EXTERNAL"
		c["employeeType"] = "EXTERNAL"
		c["organization_id"] = "org-b"
	})
	r := e.must(e.do(tok, "GET", "/v1/me", nil), 200)
	if r.body["relationship"] != "INTERNAL" || r.body["organization_id"] != "org-a" {
		t.Fatalf("token claims changed directory facts: relationship=%v org=%v", r.body["relationship"], r.body["organization_id"])
	}
}

// SEC-26: a token's azp must be an authorized client (the web client) when the claim is present.
func TestTokenAZPMustBeAnAuthorizedClient(t *testing.T) {
	e := setup(t)
	withAZP := func(v any) string {
		return e.token("alice", nil, func(c map[string]any) { c["azp"] = v })
	}
	e.must(e.do(withAZP("plm-web"), "GET", "/v1/me", nil), 200)
	for name, v := range map[string]any{"other client": "other-app", "empty": "", "not a string": 7} {
		if r := e.do(withAZP(v), "GET", "/v1/me", nil); r.status != 401 {
			t.Errorf("azp %s: want 401, got %d", name, r.status)
		}
	}
	e.must(e.do(e.token("alice", nil), "GET", "/v1/me", nil), 200) // no azp claim: accepted
}

// SEC-23: a governed project write needs If-Match; a missing header is 428, and version 0 is refused.
func TestIfMatchIsRequiredOnGovernedProjectWrites(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	id := newProject(e, carol)
	writes := map[string]struct {
		method, path string
		body         any
	}{
		"PATCH project":    {"PATCH", "/v1/projects/" + id, map[string]any{"name": "x"}},
		"lifecycle submit": {"POST", "/v1/projects/" + id + "/submit", nil},
		"responsibility":   {"POST", "/v1/projects/" + id + "/responsibilities", map[string]any{"responsibility": "sponsor", "user_id": "u-bob", "reason": "r"}},
	}
	for name, w := range writes {
		r := e.do(carol, w.method, w.path, w.body)
		if r.status != 428 || errCode(r) != "precondition_required" {
			t.Errorf("%s without If-Match: want 428 precondition_required, got %d %s", name, r.status, errCode(r))
		}
	}
	e.must(e.do(carol, "PATCH", "/v1/projects/"+id, map[string]any{"name": "x"}, "If-Match", `"0"`), 422)
	e.must(e.do(carol, "PATCH", "/v1/projects/"+id, map[string]any{"name": "x"}, "If-Match", `"1"`), 200)
}
