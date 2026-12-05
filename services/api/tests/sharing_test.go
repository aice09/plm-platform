package tests

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	sharingmock "github.com/aice09/plm-platform/services/api/internal/sharing/adapters/mock"
	sdomain "github.com/aice09/plm-platform/services/api/internal/sharing/domain"
	"github.com/aice09/plm-platform/services/api/migrations"
)

// SHR-1 tests. External grants are the EXTERNAL and RESEARCHER memberships of a project. Each test makes grants
// through the approval flow, then changes one fact and revalidates. The rule is checked on the membership row
// (status, removal reason, the journal and the owed notice), not on access, because the authorizer already hides
// a non-compliant grant from reads.

// grantExternal asks for external access as requester, approves it, and returns the membership id.
func grantExternal(t *testing.T, e *env, projectID, user, role, requester, until string) string {
	t.Helper()
	r := e.must(e.do(e.token(requester, nil), "POST", membersPath(projectID), map[string]any{"user_id": "u-" + user,
		"role": role, "sponsor_id": "u-bob", "justification": "joint study", "valid_until": until}), 202)
	e.must(decide(e, r.body["approval"].(map[string]any)["id"].(string), "approve"), 200)
	var id string
	err := e.db.Pool.QueryRow(context.Background(), `SELECT id::text FROM project_members
		WHERE project_id=$1 AND user_id=$2 AND relationship<>'INTERNAL' ORDER BY created_at DESC LIMIT 1`,
		projectID, "u-"+user).Scan(&id)
	if err != nil {
		t.Fatalf("grant of %s not found: %v", user, err)
	}
	return id
}

// grantRow is the part of a membership row the SHR-1 tests check.
type grantRow struct {
	status, reason string
	pending        bool
}

func grantState(t *testing.T, e *env, membershipID string) grantRow {
	t.Helper()
	var g grantRow
	err := e.db.Pool.QueryRow(context.Background(), `SELECT status, removal_reason, sharing_notice_pending
		FROM project_members WHERE id=$1`, membershipID).Scan(&g.status, &g.reason, &g.pending)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// revalidate runs the entry point that transfer (TRF-1) will call, and returns how many grants it ended.
func revalidate(t *testing.T, e *env, projectID string) int {
	t.Helper()
	n, err := e.app.Sharing.RevalidateProject(context.Background(), uuid.MustParse(projectID), "project transfer (test)")
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	return n
}

func untilIn(e *env, d time.Duration) string { return e.clock.Now().Add(d).Format(time.RFC3339) }

// createResearcherRole adds an external-allowed custom role that carries only project.read.
func createResearcherRole(e *env) string {
	e.t.Helper()
	admin := e.token("bob", []string{"plm-admin"})
	e.must(e.do(admin, "POST", "/v1/admin/roles", map[string]any{"key": "researcher", "name": "Researcher",
		"permissions": []string{"project.read"}, "external_allowed": true, "reason": "research desk"}), 201)
	return "researcher"
}

// SEC-13 and SEC-28: a role that stops being external-allowed ends the external grants that hold it.
func TestRevalidationEndsGrantWhenRoleLeavesExternalAllowance(t *testing.T) {
	e := setup(t)
	createResearcherRole(e)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "researcher", "carol", untilIn(e, 48*time.Hour))
	if n := revalidate(t, e, id); n != 0 {
		t.Fatalf("a compliant grant must stand, %d ended", n)
	}
	e.must(e.do(e.token("bob", []string{"plm-admin"}), "PUT", "/v1/admin/roles/researcher", map[string]any{"name": "Researcher",
		"permissions": []string{"project.read"}, "external_allowed": false, "reason": "internal only now"}), 200)
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("the grant must end once its role is internal only, got %d", n)
	}
	g := grantState(t, e, ms)
	if g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleRoleAllowance) || !g.pending {
		t.Fatalf("grant not revoked with the SEC-13 rule and a notice owed: %+v", g)
	}
	if n := countEvents(t, e, id, "member_revoked"); n != 1 {
		t.Fatalf("the revocation must be journaled once, got %d", n)
	}
}

// SEC-13: an external-allowed role whose permissions grew beyond ExternalPermissions ends its external grants.
// The admin API refuses that shape, so the test writes it straight to the catalog table, as drift would.
func TestRevalidationEndsGrantWhenRolePermissionsExceedAllowance(t *testing.T) {
	e := setup(t)
	createResearcherRole(e)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "researcher", "carol", untilIn(e, 48*time.Hour))
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE project_roles SET permissions = '{project.read,members.read}'
		WHERE key='researcher'`); err != nil {
		t.Fatal(err)
	}
	e.app.Catalog.Invalidate()
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("a role with permissions beyond the external allowance must end the grant, got %d", n)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleRoleAllowance) {
		t.Fatalf("want the SEC-13 rule as the reason: %+v", g)
	}
}

// RESTRICTED: an external grant on a RESTRICTED project ends. Internal members of that project are not touched.
func TestRevalidationEndsExternalGrantOnRestrictedProject(t *testing.T) {
	e := setup(t)
	id := newProjectIn(e, "RESTRICTED")
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	seedOwner(e, id, "dave")
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("an external grant on a RESTRICTED project must end, got %d", n)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleRestricted) {
		t.Fatalf("want the RESTRICTED rule as the reason: %+v", g)
	}
	if n := count(t, e, `SELECT count(*) FROM project_members WHERE project_id=$1 AND user_id='u-dave' AND status='ACTIVE'`, id); n != 1 {
		t.Fatalf("an internal member of a RESTRICTED project must not be revalidated, active rows: %d", n)
	}
}

// spec 4.3: a grantee who is inactive, or gone from the directory, loses the grant.
func TestRevalidationEndsGrantWhenGranteeIsInactive(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	u := e.dir.Users["u-ext"]
	u.Active = false
	e.dir.Users["u-ext"] = u
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("an inactive grantee must lose the grant, got %d", n)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleUserInactive) {
		t.Fatalf("want the subject-active rule as the reason: %+v", g)
	}
}

// spec 4.4 and 11.5: a sponsor who is no longer an active internal user ends the grant.
func TestRevalidationEndsGrantWhenSponsorLeaves(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	u := e.dir.Users["u-bob"]
	u.Active = false
	e.dir.Users["u-bob"] = u
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("a grant whose sponsor left must end, got %d", n)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleSponsor) {
		t.Fatalf("want the sponsor rule as the reason: %+v", g)
	}
}

// SEC-2: the requester's rights are checked again. A grant made by an owner ends when that owner loses members.manage.
func TestRevalidationEndsGrantWhenRequesterLostRights(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	seedOwner(e, id, "dave")
	seedOwner(e, id, "erin")
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "dave", untilIn(e, 48*time.Hour))
	if n := revalidate(t, e, id); n != 0 {
		t.Fatalf("while the requester still holds owner rights the grant must stand, %d ended", n)
	}
	var daveMembership string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT id::text FROM project_members
		WHERE project_id=$1 AND user_id='u-dave' AND role_key='owner'`, id).Scan(&daveMembership); err != nil {
		t.Fatal(err)
	}
	e.must(e.do(e.token("carol", nil), "DELETE", membersPath(id)+"/"+daveMembership+"?reason=left+the+project", nil, "If-Match", e.membershipETag(daveMembership)), 200)
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("a grant whose requester lost members.manage must end, got %d", n)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleGrantCeiling) {
		t.Fatalf("want the SEC-2 rule as the reason: %+v", g)
	}
}

// A grant that passes every rule is left alone, and revalidating twice changes nothing more.
func TestRevalidationKeepsCompliantGrant(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	for i := 0; i < 2; i++ {
		if n := revalidate(t, e, id); n != 0 {
			t.Fatalf("pass %d: a compliant grant ended", i)
		}
	}
	if g := grantState(t, e, ms); g.status != "ACTIVE" || g.pending {
		t.Fatalf("a compliant grant must stay ACTIVE with nothing owed: %+v", g)
	}
}

// spec 7.3 and 18.4: when an external grant expires, the expiry job revalidates the project's other external
// grants, so a grant that has become non-compliant ends in the same run.
func TestExpiryRevalidatesOtherExternalGrants(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	short := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 24*time.Hour))
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2",
		Relationship: "EXTERNAL", Active: true, OrgID: "org-x"}
	long := grantExternal(t, e, id, "ext2", "external_collaborator", "carol", untilIn(e, 72*time.Hour))
	u := e.dir.Users["u-ext2"]
	u.Active = false
	e.dir.Users["u-ext2"] = u

	e.clock.Advance(25 * time.Hour)
	if n, err := e.app.Members.ExpireDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	if g := grantState(t, e, short); g.status != "EXPIRED" || !g.pending {
		t.Fatalf("the expired grant must owe a notice: %+v", g)
	}
	if g := grantState(t, e, long); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleUserInactive) {
		t.Fatalf("the other grant must be revalidated at expiry: %+v", g)
	}
}

// A removed external grant owes Data Sharing a notice; once a port accepts it, the notice is sent once and cleared.
func TestNoticeIsSentOnceAndCleared(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	e.must(e.do(e.token("carol", nil), "DELETE", membersPath(id)+"/"+ms+"?reason=study+over", nil, "If-Match", e.membershipETag(ms)), 200)
	if g := grantState(t, e, ms); g.status != "REMOVED" || !g.pending {
		t.Fatalf("a removed external grant must owe a notice: %+v", g)
	}
	port := sharingmock.New()
	e.app.ConnectDataSharing(port)
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("dispatch: %d %v", n, err)
	}
	notice, ok := port.Notice(uuid.MustParse(ms))
	if !ok || notice.Status != "REMOVED" || notice.Reason != "study over" {
		t.Fatalf("data sharing must receive the removal: %v %+v", ok, notice)
	}
	if g := grantState(t, e, ms); g.pending {
		t.Fatal("a delivered notice must be cleared")
	}
	if n := countEvents(t, e, id, "sharing_notice_sent"); n != 1 {
		t.Fatalf("the delivery must be journaled once, got %d", n)
	}
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err != nil || n != 0 {
		t.Fatalf("a cleared notice must not be sent again: %d %v", n, err)
	}
}

// With no Data Sharing adapter configured, grants are still ended in PLM and the notice waits in the database.
func TestNoticesWaitWhileDataSharingIsDisabled(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	e.must(e.do(e.token("carol", nil), "DELETE", membersPath(id)+"/"+ms+"?reason=done", nil, "If-Match", e.membershipETag(ms)), 200)
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err != nil || n != 0 {
		t.Fatalf("disabled adapter must send nothing: %d %v", n, err)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !g.pending {
		t.Fatalf("the notice must stay owed while disabled: %+v", g)
	}
	port := sharingmock.New()
	e.app.ConnectDataSharing(port)
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("the owed notice must go out once a port is connected: %d %v", n, err)
	}
}

// Migration 0009: external grants that ended before the upgrade were never announced, so each owes a notice
// afterwards. Active grants and internal memberships owe nothing.
func TestSharingNoticeBackfillOnUpgrade(t *testing.T) {
	ctx := context.Background()
	e := setupOn(t, freshDBFrom(t, migrationsBefore(t, "0009")))
	now := e.clock.Now()
	project := uuid.New()
	if _, err := e.db.Pool.Exec(ctx, `INSERT INTO projects (id, code, name, objective, type, classification, status,
		owner_organization_id, primary_department_id, sponsor_id, manager_id, version, created_at, updated_at)
		VALUES ($1,'PRJ-BF','Backfill','o','RESEARCH','INTERNAL','ACTIVE','org-a','dept-a1','u-bob','u-carol',1,$2,$2)`,
		project, now); err != nil {
		t.Fatal(err)
	}
	insert := func(user, relationship, status string, removed bool) {
		t.Helper()
		var removedAt *time.Time
		if removed {
			removedAt = &now
		}
		sponsor, until := "", (*time.Time)(nil)
		if relationship != "INTERNAL" {
			sponsor = "u-bob"
			u := now.Add(time.Hour)
			until = &u
		}
		role := "contributor"
		if relationship != "INTERNAL" {
			role = "external_collaborator"
		}
		if _, err := e.db.Pool.Exec(ctx, `INSERT INTO project_members (id, project_id, user_id, role_key, relationship,
			status, valid_from, valid_until, added_by, sponsor_id, justification, approval_ref, removed_at, version, created_at)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, 'seed', $8, '', '', $9, 1, $6)`,
			project, user, role, relationship, status, now.Add(-time.Hour), until, sponsor, removedAt); err != nil {
			t.Fatal(err)
		}
	}
	insert("u-expired", "EXTERNAL", "EXPIRED", false)
	insert("u-removed", "RESEARCHER", "REMOVED", true)
	insert("u-active", "EXTERNAL", "ACTIVE", false)
	insert("u-internal", "INTERNAL", "REMOVED", true)

	if n, err := database.Migrate(ctx, e.db, migrations.FS, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n < 1 {
		t.Fatalf("upgrade: %d %v", n, err)
	}
	owed := map[string]bool{}
	rows, err := e.db.Pool.Query(ctx, `SELECT user_id, sharing_notice_pending FROM project_members`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var user string
		var pending bool
		if err := rows.Scan(&user, &pending); err != nil {
			t.Fatal(err)
		}
		owed[user] = pending
	}
	rows.Close()
	want := map[string]bool{"u-expired": true, "u-removed": true, "u-active": false, "u-internal": false}
	for user, w := range want {
		if owed[user] != w {
			t.Fatalf("%s: notice owed = %v, want %v (all: %v)", user, owed[user], w, owed)
		}
	}
}

// A refused notice stays owed, and is sent when Data Sharing answers again.
func TestRefusedNoticeStaysOwed(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	e.must(e.do(e.token("carol", nil), "DELETE", membersPath(id)+"/"+ms+"?reason=done", nil, "If-Match", e.membershipETag(ms)), 200)
	port := sharingmock.New()
	port.SetFail(errors.New("data sharing unavailable"))
	e.app.ConnectDataSharing(port)
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err == nil || n != 0 {
		t.Fatalf("a refused notice must be reported and not counted: %d %v", n, err)
	}
	if g := grantState(t, e, ms); !g.pending {
		t.Fatal("a refused notice must stay owed")
	}
	port.SetFail(nil)
	if n, err := e.app.Sharing.Dispatch(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("the retry must send it: %d %v", n, err)
	}
}
