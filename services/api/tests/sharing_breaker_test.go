package tests

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	sharingmock "github.com/aice09/plm-platform/services/api/internal/sharing/adapters/mock"
	sharingapp "github.com/aice09/plm-platform/services/api/internal/sharing/application"
	sdomain "github.com/aice09/plm-platform/services/api/internal/sharing/domain"
)

// SHR-9, SHR-10 and SHR-11 tests. They reuse the SHR-1 helpers in sharing_test.go.

// recordAlarm is the application.Alarm the breaker tests use; it counts halted runs.
type recordAlarm struct{ halted int }

func (a *recordAlarm) RevocationsHalted(context.Context, kernel.ID, int, int) { a.halted++ }

var _ sharingapp.Alarm = (*recordAlarm)(nil)

// addDirectoryUser puts a directory entry in the mock directory, so grants can be made to it.
func addDirectoryUser(e *env, name, relationship string) {
	e.t.Helper()
	e.dir.Users[kernel.ExternalRef("u-"+name)] = organization.User{ID: kernel.ExternalRef("u-" + name), Username: name, DisplayName: name,
		Relationship: relationship, Active: true, OrgID: "org-a"}
}

// SHR-9: the breaker counts directory reads of grantees and sponsors before it revokes anything. The fixture is
// bob (sponsor of every grant) and N external grantees. The project owner has no membership row, so a run reads
// N grantees and N sponsors: 2N reads. Two external grants with both removed is 2 of 4 = 0.5.
func TestBreakerThresholdBoundaries(t *testing.T) {
	cases := []struct {
		name        string
		externals   int
		internals   int      // internal members of the project; they can't be revoked, so they must not dilute the share
		remove      []string // directory entries removed before the run (grantees are "ext1".., sponsor is "bob")
		threshold   float64  // 0 leaves the service on its default
		wantHalted  bool
		wantRevoked int
	}{
		{name: "one departure in a small project is revoked", externals: 1, remove: []string{"ext1"}, wantRevoked: 1},
		{name: "a share below the threshold is revoked", externals: 2, remove: []string{"ext1", "ext2"},
			threshold: 0.51, wantRevoked: 2},
		{name: "a share at the threshold halts", externals: 2, remove: []string{"ext1", "ext2"},
			threshold: 0.5, wantHalted: true},
		{name: "missing sponsors count toward the share", externals: 2, remove: []string{"bob"},
			threshold: 0.5, wantHalted: true},
		{name: "the default threshold is 0.2", externals: 2, remove: []string{"ext1", "ext2"}, wantHalted: true},
		{name: "internal members do not dilute the share", externals: 2, internals: 8, remove: []string{"ext1", "ext2"},
			wantHalted: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t)
			id := newProject(e, e.token("alice", nil))
			for i := 1; i <= tc.internals; i++ {
				name := fmt.Sprintf("int%d", i)
				addDirectoryUser(e, name, "INTERNAL")
				seedOwner(e, id, name)
			}
			var grants []string
			for i := 1; i <= tc.externals; i++ {
				name := fmt.Sprintf("ext%d", i)
				addDirectoryUser(e, name, "EXTERNAL")
				grants = append(grants, grantExternal(t, e, id, name, "external_collaborator", "carol", untilIn(e, 48*time.Hour)))
			}
			for _, name := range tc.remove {
				delete(e.dir.Users, kernel.ExternalRef("u-"+name))
			}
			alarm := &recordAlarm{}
			e.app.Sharing.Alarm = alarm
			e.app.Sharing.MissingThreshold = tc.threshold

			n, err := e.app.Sharing.RevalidateProject(context.Background(), uuid.MustParse(id), "breaker test")
			if tc.wantHalted {
				if !errors.Is(err, sharingapp.ErrRevocationsHalted) || n != 0 {
					t.Fatalf("want the run halted with nothing revoked, got %d revoked, err %v", n, err)
				}
				if alarm.halted != 1 {
					t.Fatalf("a halted run must alert once, alerted %d times", alarm.halted)
				}
				for _, ms := range grants {
					if g := grantState(t, e, ms); g.status != "ACTIVE" || g.pending {
						t.Fatalf("a halted run must leave every grant ACTIVE with nothing owed: %+v", g)
					}
				}
				return
			}
			if err != nil || n != tc.wantRevoked {
				t.Fatalf("want %d revoked and no halt, got %d, err %v", tc.wantRevoked, n, err)
			}
			if alarm.halted != 0 {
				t.Fatalf("a run that is not halted must not alert, alerted %d times", alarm.halted)
			}
		})
	}
}

// SHR-9: with one grantee missing out of two, the run stays under the threshold, so only the missing grant ends
// and the present one stands.
func TestBreakerRevokesOnlyTheMissingGrantee(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	addDirectoryUser(e, "ext1", "EXTERNAL")
	addDirectoryUser(e, "ext2", "EXTERNAL")
	present := grantExternal(t, e, id, "ext1", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	gone := grantExternal(t, e, id, "ext2", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	delete(e.dir.Users, "u-ext2")
	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("a single departure below the threshold must be revoked, got %d", n)
	}
	if g := grantState(t, e, present); g.status != "ACTIVE" {
		t.Fatalf("the grant of the present grantee must stand: %+v", g)
	}
	if g := grantState(t, e, gone); g.status != "REMOVED" {
		t.Fatalf("the grant of the missing grantee must end: %+v", g)
	}
}

// SHR-9: a clean run revokes nothing and does not alert.
func TestBreakerLeavesCleanRunAlone(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	alarm := &recordAlarm{}
	e.app.Sharing.Alarm = alarm
	if n := revalidate(t, e, id); n != 0 || alarm.halted != 0 {
		t.Fatalf("a clean run revoked %d and alerted %d times", n, alarm.halted)
	}
	if g := grantState(t, e, ms); g.status != "ACTIVE" {
		t.Fatalf("a clean run must leave the grant ACTIVE: %+v", g)
	}
}

// SHR-10: Revoke is idempotent per membership id. A notice the port accepted, whose clearing commit then failed,
// is sent again with the same id, and the port keeps one notice for that membership.
func TestRevokeIsIdempotentPerMembership(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	e.must(e.do(e.token("carol", nil), "DELETE", membersPath(id)+"/"+ms+"?reason=study+over", nil, "If-Match", e.membershipETag(ms)), 200)

	// A deferred constraint trigger refuses the commit that clears the notice, after the port has accepted it.
	if _, err := e.db.Pool.Exec(ctx, `CREATE FUNCTION plm_test_refuse_clear() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'commit refused in test'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Pool.Exec(ctx, `CREATE CONSTRAINT TRIGGER plm_test_refuse_clear AFTER UPDATE ON project_members
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (OLD.sharing_notice_pending AND NOT NEW.sharing_notice_pending)
		EXECUTE FUNCTION plm_test_refuse_clear()`); err != nil {
		t.Fatal(err)
	}
	port := sharingmock.New()
	e.app.ConnectDataSharing(port)
	if n, err := e.app.Sharing.Dispatch(ctx, 10); err == nil || n != 0 {
		t.Fatalf("a refused commit must be reported and not counted: %d %v", n, err)
	}
	if port.Accepted() != 1 || port.Calls() != 1 {
		t.Fatalf("the port must have accepted the notice once: accepted %d, calls %d", port.Accepted(), port.Calls())
	}
	if g := grantState(t, e, ms); !g.pending {
		t.Fatal("the notice must stay owed when its commit failed")
	}

	if _, err := e.db.Pool.Exec(ctx, `DROP TRIGGER plm_test_refuse_clear ON project_members`); err != nil {
		t.Fatal(err)
	}
	if n, err := e.app.Sharing.Dispatch(ctx, 10); err != nil || n != 1 {
		t.Fatalf("the owed notice must be resent: %d %v", n, err)
	}
	if port.Calls() != 2 || port.Accepted() != 1 {
		t.Fatalf("the resend must reach the port again and still hold one notice: calls %d, accepted %d",
			port.Calls(), port.Accepted())
	}
	if g := grantState(t, e, ms); g.pending {
		t.Fatal("the resent notice must clear")
	}
	if n := countEvents(t, e, id, "sharing_notice_sent"); n != 1 {
		t.Fatalf("the delivery must be journaled once, got %d", n)
	}
}

// SHR-11: a grant stored as INTERNAL whose person is EXTERNAL in the directory now is revalidated. The owner
// role is not external-allowed, so the grant ends under the SEC-13 rule and a notice is owed.
func TestRevalidationReadsDirectoryRelationshipForInternalRow(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	addDirectoryUser(e, "ivan", "INTERNAL")
	seedOwner(e, id, "ivan")
	u := e.dir.Users["u-ivan"]
	u.Relationship = "EXTERNAL"
	e.dir.Users["u-ivan"] = u

	if n := revalidate(t, e, id); n != 1 {
		t.Fatalf("an INTERNAL row that the directory reports as EXTERNAL must be revalidated, got %d", n)
	}
	var ms string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT id::text FROM project_members
		WHERE project_id=$1 AND user_id='u-ivan'`, id).Scan(&ms); err != nil {
		t.Fatal(err)
	}
	if g := grantState(t, e, ms); g.status != "REMOVED" || !strings.HasPrefix(g.reason, sdomain.RuleRoleAllowance) || !g.pending {
		t.Fatalf("want the SEC-13 rule and a notice owed: %+v", g)
	}
}

// SHR-11: a stored EXTERNAL grant whose person is INTERNAL in the directory now is not an external grant, so the
// external rules do not apply to it and it stands.
func TestRevalidationReadsDirectoryRelationshipForExternalRow(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ms := grantExternal(t, e, id, "ext", "external_collaborator", "carol", untilIn(e, 48*time.Hour))
	u := e.dir.Users["u-ext"]
	u.Relationship = "INTERNAL"
	e.dir.Users["u-ext"] = u
	if n := revalidate(t, e, id); n != 0 {
		t.Fatalf("a grantee the directory reports as INTERNAL is not revalidated as external, got %d ended", n)
	}
	if g := grantState(t, e, ms); g.status != "ACTIVE" || g.pending {
		t.Fatalf("the grant must stand with nothing owed: %+v", g)
	}
}
