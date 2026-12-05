package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// SEC-2 and SEC-3 (threat model F-1, F-3): who may grant a project role, and who may decide an approval.

// ownerPermissions is every permission of the owner role; a custom role with them can only be refused by the owner rule.
var ownerPermissions = []string{"project.read", "project.update", "project.lifecycle", "members.read", "members.manage",
	"departments.manage", "history.read", "history.export", "finance.read", "finance.request", "resources.read",
	"resources.request", "governance.request"}

var approveBody = map[string]any{"decision": "approve", "reason": "ok"}

func membersPath(id string) string { return "/v1/projects/" + id + "/members" }

// grant is the body that adds an internal user to a project with role.
func grantBody(user, role string) map[string]any {
	return map[string]any{"user_id": "u-" + user, "role": role}
}

func errMessage(r resp) string {
	m, _ := r.body["error"].(map[string]any)
	s, _ := m["message"].(string)
	return s
}

// wantForbidden asserts a 403 whose message names the refused rule.
func wantForbidden(t *testing.T, r resp, mentions string) {
	t.Helper()
	if r.status != 403 {
		t.Fatalf("want 403, got %d: %v", r.status, r.body)
	}
	if !strings.Contains(errMessage(r), mentions) {
		t.Fatalf("want a refusal mentioning %q, got %q", mentions, errMessage(r))
	}
}

// seedOwner makes user an owner straight in the database: no code path creates owners today.
func seedOwner(e *env, projectID, user string) {
	e.t.Helper()
	_, err := e.db.Pool.Exec(context.Background(), `INSERT INTO project_members (id, project_id, user_id, role_key,
		relationship, status, valid_from, added_by, version, created_at)
		VALUES (gen_random_uuid(), $1::uuid, $2, 'owner', 'INTERNAL', 'ACTIVE', '2000-01-01T00:00:00Z', 'seed', 1, now())`,
		projectID, "u-"+user)
	if err != nil {
		e.t.Fatal(err)
	}
}

// newProjectIn creates a project of the given classification.
func newProjectIn(e *env, classification string) string {
	e.t.Helper()
	r := e.must(e.do(e.token("alice", nil), "POST", "/v1/projects", map[string]any{"name": "Vault", "objective": "o",
		"justification": "j", "classification": classification, "owner_organization_id": "org-a",
		"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"}), 201)
	return r.body["id"].(string)
}

// requestExternal asks for external access for user on the project and returns the approval id.
func requestExternal(e *env, tok, id, user string) string {
	e.t.Helper()
	until := e.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)
	r := e.must(e.do(tok, "POST", membersPath(id), map[string]any{"user_id": "u-" + user,
		"role": "external_collaborator", "sponsor_id": "u-bob", "justification": "study", "valid_until": until}), 202)
	return r.body["approval"].(map[string]any)["id"].(string)
}

// Acceptance of SEC-2 at request time: a manager cannot grant owner, cannot grant beyond its rights, cannot
// self-add; an owner can grant owner.
func TestMembershipGrantCeilingAtRequest(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	id := newProject(e, alice)
	seedOwner(e, id, "dave")

	wantForbidden(t, e.do(carol, "POST", membersPath(id), grantBody("erin", "owner")), "only a project owner")
	// auditor carries history.export, which a manager does not hold
	wantForbidden(t, e.do(carol, "POST", membersPath(id), grantBody("erin", "auditor")), "history.export")
	// the manager is itself a contributor-level holder, but may not add itself
	wantForbidden(t, e.do(carol, "POST", membersPath(id), grantBody("carol", "contributor")), "yourself")

	e.must(e.do(e.token("dave", nil), "POST", membersPath(id), grantBody("erin", "owner")), 201)
}

// Only an owner grants owner. A custom role with every owner permission passes the ceiling, so the refusal
// here comes from the owner rule alone.
func TestOnlyAnOwnerGrantsOwner(t *testing.T) {
	e := setup(t)
	admin := e.token("bob", []string{"plm-admin"})
	id := newProject(e, e.token("alice", nil))
	seedOwner(e, id, "dave")

	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "deputy", "name": "Deputy",
		"permissions": ownerPermissions, "reason": "deputy for owners"}), 201)
	e.must(e.do(e.token("dave", nil), "POST", membersPath(id), grantBody("erin", "deputy")), 201)

	wantForbidden(t, e.do(e.token("erin", nil), "POST", membersPath(id), grantBody("alice", "owner")), "only a project owner")
}

// The ceiling is also checked when an approved external access executes, against the requester's rights at
// that moment. A requester who lost members.manage before the decision gets no membership; the approval stays pending.
func TestGrantCeilingHoldsWhenTheApprovalExecutes(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	dave := e.token("dave", nil)

	lost, kept := newProject(e, alice), newProject(e, alice)
	membership := map[string]string{}
	for _, id := range []string{lost, kept} {
		r := e.must(e.do(carol, "POST", membersPath(id), grantBody("dave", "manager")), 201)
		membership[id] = r.body["membership"].(map[string]any)["id"].(string)
	}
	aLost := requestExternal(e, dave, lost, "ext")
	aKept := requestExternal(e, dave, kept, "ext")

	e.must(e.do(carol, "DELETE", membersPath(lost)+"/"+membership[lost]+"?reason=rotated", nil, "If-Match", e.membershipETag(membership[lost])), 200)
	wantForbidden(t, e.do(approver, "POST", "/v1/approvals/"+aLost+"/decision", approveBody, "If-Match", e.approvalETag(aLost)), "members.manage")
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aLost, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("a refused execution must leave the approval pending, got %v", st)
	}

	// control: the same request, with the requester still a manager, executes
	e.must(e.do(approver, "POST", "/v1/approvals/"+aKept+"/decision", approveBody, "If-Match", e.approvalETag(aKept)), 200)
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aKept, nil), 200).body["status"]; st != "EXECUTED" {
		t.Fatalf("control approval should execute, got %v", st)
	}
}

// An external identity holding plm-approver cannot decide, and the queue, the detail and the decision hide
// RESTRICTED and unreadable projects. An internal approver still decides end to end.
func TestExternalApproverCannotDecideAndSeesOnlyReadableRows(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	ext := e.token("ext", []string{"plm-approver"})
	auditor := e.token("auditor", []string{"plm-auditor"})
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-x"}

	open, secret, hidden := newProject(e, alice), newProjectIn(e, "RESTRICTED"), newProject(e, alice)
	// ext collaborates on open and on secret; secret is RESTRICTED, so ext cannot read it
	for _, id := range []string{open, secret} {
		aid := requestExternal(e, carol, id, "ext")
		if st := e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), 200).body["status"]; st != "EXECUTED" {
			t.Fatalf("internal approver must execute the approval end to end, got %v", st)
		}
	}
	aOpen := requestExternal(e, carol, open, "ext2")
	aSecret := requestExternal(e, carol, secret, "ext2")
	aHidden := requestExternal(e, carol, hidden, "ext2")

	items := e.must(e.do(ext, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != aOpen {
		t.Fatalf("external approver must see only the readable project's approval, got %v", items)
	}
	for _, aid := range []string{aOpen, aSecret, aHidden} {
		wantForbidden(t, e.do(ext, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), "internal users")
	}
	e.must(e.do(ext, "GET", "/v1/approvals/"+aOpen, nil), 200)
	e.must(e.do(ext, "GET", "/v1/approvals/"+aSecret, nil), 404)
	e.must(e.do(ext, "GET", "/v1/approvals/"+aHidden, nil), 404)
	// internal auditors read every project's approvals, RESTRICTED included
	e.must(e.do(auditor, "GET", "/v1/approvals/"+aSecret, nil), 200)
	// an external auditor gets the auditor's read access only where the project allows external reads
	extAuditor := e.token("ext", []string{"plm-auditor"})
	e.must(e.do(extAuditor, "GET", "/v1/approvals/"+aSecret, nil), 404)
	e.must(e.do(extAuditor, "GET", "/v1/approvals/"+aOpen, nil), 200)
	for _, aid := range []string{aOpen, aSecret, aHidden} {
		if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
			t.Fatalf("refused decisions must leave approvals pending, got %v", st)
		}
	}
}

// An active INTERNAL platform approver needs no project membership: it sees the queue, the detail and the
// project filter of a project it does not belong to, and decides.
func TestInternalApproverNeedsNoProjectMembership(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	erin := e.token("erin", []string{"plm-approver"})
	project := newProject(e, alice)
	aid := requestExternal(e, carol, project, "ext")

	items := e.must(e.do(erin, "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != aid {
		t.Fatalf("an internal approver sees the queue without membership, got %v", items)
	}
	e.must(e.do(erin, "GET", "/v1/approvals/"+aid, nil), 200)
	if n := len(e.must(e.do(erin, "GET", "/v1/approvals?project="+project, nil), 200).body["items"].([]any)); n != 1 {
		t.Fatalf("the project filter must work for an internal approver, got %d rows", n)
	}
	if st := e.must(e.do(erin, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), 200).body["status"]; st != "EXECUTED" {
		t.Fatalf("an internal approver decides without membership, got %v", st)
	}
}

// The subject of a membership change cannot decide it, even when the directory now records them as internal
// staff holding the approver role.
func TestSubjectOfAChangeCannotDecideIt(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-x"}
	project := newProject(e, alice)
	aid := requestExternal(e, carol, project, "ext2")

	subject := e.dir.Users["u-ext2"]
	subject.Relationship = "INTERNAL"
	e.dir.Users["u-ext2"] = subject

	ext2 := e.token("ext2", []string{"plm-approver"})
	wantForbidden(t, e.do(ext2, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), "separation of duties")
	if st := e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("the subject's refused decision must leave the approval pending, got %v", st)
	}
}

// SEC-32: when the requester has left the directory, approving an external access is a 409 conflict, not a 404,
// and the approval stays pending.
func TestApprovalWhoseRequesterLeftIsConflictAndStaysPending(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	project := newProject(e, alice)
	aid := requestExternal(e, carol, project, "ext")
	delete(e.dir.Users, "u-carol")

	r := e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid))
	if r.status != 409 || errCode(r) != "conflict" {
		t.Fatalf("want 409 conflict when the requester left the directory, got %d %v", r.status, r.body)
	}
	if st := e.must(e.do(approver, "GET", "/v1/approvals/"+aid, nil), 200).body["status"]; st != "PENDING" {
		t.Fatalf("the refused decision must leave the approval pending, got %v", st)
	}
}
