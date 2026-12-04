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
	e.must(e.do(approver, "POST", "/v1/approvals/"+requestExternal(e, carol, open, "ext")+"/decision", approveBody), 200)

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
