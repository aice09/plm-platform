package tests

import (
	"context"
	"testing"
	"time"

	gapp "github.com/aice09/plm-platform/services/api/internal/governance/application"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// SEC-3: the queue pages over readable rows only. Hidden rows queued before readable ones must not shorten the
// pages, and the cursor must reach every readable row exactly once.
func TestQueuePagesSkipUnreadableRows(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	ext := e.token("ext", []string{"plm-approver"})
	for _, u := range []string{"ext2", "ext3"} {
		e.dir.Users[kernel.ExternalRef("u-"+u)] = organization.User{ID: kernel.ExternalRef("u-" + u), Username: u,
			DisplayName: u, Relationship: "EXTERNAL", Active: true, OrgID: "org-x"}
	}
	open, hidden := newProject(e, alice), newProject(e, alice)
	// ext reads open, through an approved external access
	aid := requestExternal(e, carol, open, "ext")
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), 200)

	// the unreadable requests are queued first, a second apart so the queue order is fixed
	var queued []string
	for _, step := range []struct{ project, user string }{{hidden, "ext2"}, {hidden, "ext3"}, {open, "ext2"}, {open, "ext3"}} {
		e.clock.Advance(time.Second)
		queued = append(queued, requestExternal(e, carol, step.project, step.user))
	}
	visibleA, visibleB := queued[2], queued[3]

	first := e.must(e.do(ext, "GET", "/v1/approvals?status=PENDING&limit=1", nil), 200)
	items := first.body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != visibleA {
		t.Fatalf("first page must hold the first readable row, got %v", items)
	}
	cursor, _ := first.body["next_cursor"].(string)
	if cursor == "" {
		t.Fatal("first page must point at the next readable row")
	}
	second := e.must(e.do(ext, "GET", "/v1/approvals?status=PENDING&limit=1&cursor="+cursor, nil), 200)
	items = second.body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != visibleB {
		t.Fatalf("second page must hold the second readable row, got %v", items)
	}
	if next, _ := second.body["next_cursor"].(string); next != "" {
		t.Fatalf("no readable row is left, yet the cursor is %q", next)
	}
}

// The HTTP filter is checked by the handler before the service runs, so this calls the governance service
// directly: a project filter naming an unreadable project is not found, even for an approver.
func TestQueueFilterOnUnreadableProjectIsNotFound(t *testing.T) {
	e := setup(t)
	alice, carol := newProject(e, e.token("alice", nil)), e.token("carol", nil)
	hidden := alice
	requestExternal(e, carol, hidden, "ext")
	ext := identity.Subject{UserID: "u-ext", Active: true, Relationship: identity.External,
		PlatformRoles: []string{identity.RoleApprover}}

	id, err := kernel.ParseID(hidden)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.app.Governance.List(context.Background(), ext, gapp.ListFilter{ProjectID: &id, Limit: 10})
	if kernel.CodeOf(err) != kernel.CodeNotFound {
		t.Fatalf("filter on an unreadable project must be not found, got %v", err)
	}
}

// SEC-30: a plm-security holder who cannot read a project gets the same 404 for a project that exists and one that
// does not, so the filter does not reveal which RESTRICTED codes exist. A reader of the project gets 200.
func TestQueueFilterRevealsNoProjectExistence(t *testing.T) {
	e := setup(t)
	carol := e.token("carol", nil)
	security := e.token("dave", []string{"plm-security"})
	secret := newProjectIn(e, "RESTRICTED")
	code := e.must(e.do(e.token("bob", []string{"plm-admin"}), "GET", "/v1/projects/"+secret, nil), 200).body["code"].(string)

	filters := map[string]string{"existing code": code, "existing id": secret,
		"missing code": "PRJ-0000-0000", "missing id": kernel.NewID().String()}
	var want resp
	for name, ref := range filters {
		r := e.do(security, "GET", "/v1/approvals?project="+ref, nil)
		if r.status != 404 {
			t.Fatalf("%s: a plm-security holder who cannot read the project must get 404, got %d %v", name, r.status, r.body)
		}
		if want.status == 0 {
			want = r
		} else if errCode(r) != errCode(want) || errMessage(r) != errMessage(want) {
			t.Fatalf("%s: the 404 must match the one for a missing project, got %q and %q", name, errMessage(r), errMessage(want))
		}
	}
	e.must(e.do(carol, "GET", "/v1/approvals?project="+code, nil), 200) // the manager reads the project
}

// SEC-31: hidden rows cost scanning but never a result, so one request scans at most 10 times the page size. A
// queue with more hidden rows than that returns an empty page with a cursor, and the cursors reach the readable row.
func TestQueueScanIsCappedPerRequest(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	ext := e.token("ext", []string{"plm-approver"})
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-x"}
	open, hidden := newProject(e, alice), newProject(e, alice)
	aid := requestExternal(e, carol, open, "ext")
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), 200)

	for i := 0; i < 12; i++ { // more than 10 hidden rows queued before the readable one
		e.clock.Advance(time.Second)
		requestExternal(e, carol, hidden, "ext2")
	}
	e.clock.Advance(time.Second)
	visible := requestExternal(e, carol, open, "ext2")

	first := e.must(e.do(ext, "GET", "/v1/approvals?status=PENDING&limit=1", nil), 200)
	if items := first.body["items"].([]any); len(items) != 0 {
		t.Fatalf("the first request scans 10 rows, all hidden, and must return none, got %v", items)
	}
	cursor, _ := first.body["next_cursor"].(string)
	found := 0
	for pages := 0; cursor != "" && pages < 20; pages++ {
		page := e.must(e.do(ext, "GET", "/v1/approvals?status=PENDING&limit=1&cursor="+cursor, nil), 200)
		for _, it := range page.body["items"].([]any) {
			if it.(map[string]any)["id"] != visible {
				t.Fatalf("only the readable approval may be returned, got %v", it)
			}
			found++
		}
		cursor, _ = page.body["next_cursor"].(string)
	}
	if found != 1 || cursor != "" {
		t.Fatalf("the readable approval must come back once and the last page has no cursor, got %d, cursor %q", found, cursor)
	}
}
