package tests

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/mock"
	oapp "github.com/aice09/plm-platform/services/api/internal/organization/application"
)

// ORG-4 step A (ADR-0021): the directory sync, the cutover gate and the sync endpoints.

// stubSource is the mock directory with a user read that can fail or block, to test failures and overlap.
type stubSource struct {
	*mock.Directory
	usersErr error
	entered  chan struct{} // receives when AllUsers starts
	block    chan struct{} // AllUsers waits until this is closed
}

func (s *stubSource) AllUsers(ctx context.Context) ([]organization.User, error) {
	if s.entered != nil {
		s.entered <- struct{}{}
	}
	if s.block != nil {
		<-s.block
	}
	if s.usersErr != nil {
		return nil, s.usersErr
	}
	return s.Directory.AllUsers(ctx)
}

func syncOn(e *env, src organization.Directory) *oapp.SyncService {
	return &oapp.SyncService{Store: e.app.DirectorySyncStore, Source: src, Clock: e.clock}
}

func rowCount(t *testing.T, e *env, query string) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The first sync inserts every row; a second one with a changed, a new and a missing user updates, adds and
// deactivates them. Missing rows are never deleted, and a returning user keeps its ID.
func TestDirectorySyncInsertsUpdatesAndDeactivates(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	first, err := e.app.DirectorySync.Run(ctx)
	if err != nil || first.Status != oapp.StatusSucceeded {
		t.Fatalf("first sync: %+v %v", first, err)
	}
	if first.Counts != (oapp.Counts{Added: 2 + 3 + 8}) {
		t.Fatalf("first sync counts: %+v", first.Counts)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users"); n != 8 {
		t.Fatalf("users in tables: %d", n)
	}

	bob := e.dir.Users["u-bob"]
	bob.DisplayName = "Bobby"
	e.dir.Users["u-bob"] = bob
	e.dir.Users["u-newbie"] = organization.User{ID: "u-newbie", Username: "newbie", DisplayName: "New", OrgID: "org-a",
		DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: true}
	delete(e.dir.Users, "u-carol")
	second, err := e.app.DirectorySync.Run(ctx)
	if err != nil || second.Counts != (oapp.Counts{Added: 1, Updated: 1, Deactivated: 1}) {
		t.Fatalf("second sync counts: %+v %v", second.Counts, err)
	}
	var active bool
	var name string
	if err := e.db.Pool.QueryRow(ctx, "SELECT active, display_name FROM directory_users WHERE id = 'u-carol'").Scan(&active, &name); err != nil {
		t.Fatalf("a missing user must keep its row: %v", err)
	}
	if active {
		t.Fatal("a missing user must be inactive")
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = 'u-bob' AND display_name = 'Bobby'"); n != 1 {
		t.Fatal("a changed user must be updated under the same ID")
	}
	// the tables answer through the gate once a sync succeeded: a missing user is returned inactive, and every
	// caller refuses an inactive user
	e.clock.Advance(31 * time.Second)
	if u, err := e.app.Directory.User(ctx, "u-carol"); err != nil || u.Active {
		t.Fatalf("a missing user must read as inactive, got %+v %v", u, err)
	}

	e.dir.Users["u-carol"] = organization.User{ID: "u-carol", Username: "carol", DisplayName: "carol", OrgID: "org-a",
		DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: true}
	third, err := e.app.DirectorySync.Run(ctx)
	if err != nil || third.Counts != (oapp.Counts{Updated: 1}) {
		t.Fatalf("returning user must be reactivated, not added: %+v %v", third.Counts, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users"); n != 9 {
		t.Fatalf("no row may be deleted or duplicated: %d users", n)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = 'u-carol' AND active"); n != 1 {
		t.Fatal("a returning user keeps its ID and is active again")
	}
}

// A locked account in the source (Talaan: pwdAccountLockedTime) is stored inactive, read back inactive, and left
// out of searches. Storing it active would let a locked person sign in once the tables answer.
func TestDirectorySyncKeepsLockedUserInactive(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.dir.Users["u-locked"] = organization.User{ID: "u-locked", Username: "lockedperson", DisplayName: "Locked Person",
		OrgID: "org-a", DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: false}
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("sync: %+v %v", r, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE id = 'u-locked' AND NOT active"); n != 1 {
		t.Fatal("a locked user must be stored inactive")
	}
	e.clock.Advance(31 * time.Second)
	for _, get := range []func() (organization.User, error){
		func() (organization.User, error) { return e.app.Directory.User(ctx, "u-locked") },
		func() (organization.User, error) { return e.app.Directory.UserByUsername(ctx, "lockedperson") },
	} {
		if u, err := get(); err != nil || u.Active {
			t.Fatalf("a locked user must read as inactive: %+v %v", u, err)
		}
	}
	found, err := e.app.Directory.SearchUsers(ctx, "lockedperson", "", 20)
	if err != nil || len(found) != 0 {
		t.Fatalf("a locked user must not be found by search: %+v %v", found, err)
	}
	// unlocking in the source reactivates the same row
	u := e.dir.Users["u-locked"]
	u.Active = true
	e.dir.Users["u-locked"] = u
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Counts != (oapp.Counts{Updated: 1}) {
		t.Fatalf("unlock must update one row: %+v %v", r, err)
	}
	if got, err := e.app.Directory.User(ctx, "u-locked"); err != nil || !got.Active {
		t.Fatalf("an unlocked user must read as active: %+v %v", got, err)
	}
}

// A failed read records its code and nothing else: no error text, no DN. Both the table and the API carry no marker.
func TestDirectorySyncFailureStoresCodesOnly(t *testing.T) {
	const marker = "leaky-marker-7f3a"
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"classified", &organization.SourceError{Code: organization.SyncUnreachable,
			Err: kernel.Errf(kernel.CodeDependency, "dial %s cn=svc,ou=people", marker)}, organization.SyncUnreachable},
		{"unclassified", errors.New("raw " + marker), organization.SyncInternal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			ctx := context.Background()
			src := &stubSource{Directory: e.dir, usersErr: c.err}
			res, err := syncOn(e, src).Run(ctx)
			if err != nil || res.Status != oapp.StatusFailed || res.ErrorCode != c.code {
				t.Fatalf("want FAILED %s, got %+v %v", c.code, res, err)
			}
			var status, code string
			if err := e.db.Pool.QueryRow(ctx, "SELECT status, error_code FROM directory_sync_runs").Scan(&status, &code); err != nil {
				t.Fatal(err)
			}
			if status != "FAILED" || code != c.code {
				t.Fatalf("run row: %s %s", status, code)
			}
			var stored string
			if err := e.db.Pool.QueryRow(ctx, "SELECT r::text FROM directory_sync_runs r").Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(stored, marker) {
				t.Fatalf("the run row holds raw error text: %s", stored)
			}
			admin := e.token("alice", []string{"plm-admin"})
			runs := fmt.Sprint(e.must(e.do(admin, "GET", "/v1/admin/directory/sync-runs", nil), 200).body)
			ops := fmt.Sprint(e.must(e.do(admin, "GET", "/v1/admin/operations", nil), 200).body)
			if strings.Contains(runs, marker) || strings.Contains(ops, marker) {
				t.Fatalf("the API shows raw error text: %s / %s", runs, ops)
			}
		})
	}
}

// Two syncs at once: the second is skipped with "already running" and records nothing.
func TestDirectorySyncConcurrentRunIsSkipped(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	src := &stubSource{Directory: e.dir, entered: make(chan struct{}, 1), block: make(chan struct{})}
	svc := syncOn(e, src)
	done := make(chan error, 1)
	go func() {
		res, err := svc.Run(ctx)
		if err == nil && res.Status != oapp.StatusSucceeded {
			err = fmt.Errorf("first run: %+v", res)
		}
		done <- err
	}()
	<-src.entered // the first run holds the lock and is inside the source read
	_, err := svc.Run(ctx)
	if !errors.Is(err, oapp.ErrAlreadyRunning) || err.Error() != "already running" {
		t.Fatalf("the second run must be skipped with already running, got %v", err)
	}
	close(src.block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_sync_runs"); n != 1 {
		t.Fatalf("the skipped run must not be recorded: %d runs", n)
	}
}

// Before the first success the server reads the source; after it, the tables. The switch waits for the recheck.
func TestDirectoryCutoverServesSourceThenTables(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	alice := e.token("alice", nil)
	bobDisplay := func() string {
		return e.must(e.do(alice, "GET", "/v1/directory/users/u-bob", nil), 200).body["display_name"].(string)
	}
	if bobDisplay() != "bob" {
		t.Fatal("before any sync the source answers")
	}
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	// the source changes after the sync; the tables still hold the synced copy
	bob := e.dir.Users["u-bob"]
	bob.DisplayName = "Robert Source"
	e.dir.Users["u-bob"] = bob
	if bobDisplay() != "Robert Source" {
		t.Fatal("within 30 s of the first check the source still answers")
	}
	e.clock.Advance(30 * time.Second)
	alice = e.token("alice", nil)
	if bobDisplay() != "bob" {
		t.Fatal("after the recheck the tables answer")
	}
	// once true it sticks: a later source change is not read
	e.clock.Advance(time.Hour)
	alice = e.token("alice", nil)
	if bobDisplay() != "bob" {
		t.Fatal("the cutover must stick")
	}
}

// Dissolving a department the directory no longer lists drifts after cutover (ORG-2): the tables answer
// not_found for an inactive department, as the directory does.
func TestDissolvedDepartmentDriftsAfterCutover(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := newProject(e, e.token("alice", nil))
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	e.dir.DissolveDepartment("dept-a1")
	// dept-a1 holds 7 of the 8 users, so the bulk-removal guard stops the run until the limit is raised
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.ErrorCode != organization.SyncTooManyRemovals {
		t.Fatalf("dissolving most users' department must trip the guard: %+v %v", r, err)
	}
	e.app.DirectorySync.MaxRemovedPercent = 100
	defer func() { e.app.DirectorySync.MaxRemovedPercent = 0 }()
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("sync with a raised limit: %+v %v", r, err)
	}
	e.clock.Advance(31 * time.Second)
	res, err := e.app.Reconcile(ctx)
	if err != nil || res.Drift != 1 || res.Projects != 1 {
		t.Fatalf("dissolved department must drift after cutover: %+v %v", res, err)
	}
	var events int
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM project_events WHERE project_id=$1
		AND type='directory_drift_detected'`, id).Scan(&events)
	if events != 1 {
		t.Fatalf("want one drift event, got %d", events)
	}
}

// The organization filter finds the one member among more than 20 matching non-members, from the source and
// from the tables.
func TestDirectorySearchOrganizationFilterFindsMember(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for i := 0; i < 25; i++ {
		name := fmt.Sprintf("orgfilt%02d", i)
		e.dir.Users[kernel.ExternalRef("u-"+name)] = organization.User{ID: kernel.ExternalRef("u-" + name), Username: name,
			DisplayName: "Orgfilt Person", Relationship: "INTERNAL", Active: true, OrgID: "org-b", DepartmentID: "dept-b1"}
	}
	e.dir.Users["u-orgfilt-member"] = organization.User{ID: "u-orgfilt-member", Username: "orgfilt-member",
		DisplayName: "Orgfilt Member", Relationship: "INTERNAL", Active: true, OrgID: "org-a", DepartmentID: "dept-a1"}
	alice := e.token("alice", nil)
	check := func(stage string) {
		t.Helper()
		r := e.must(e.do(alice, "GET", "/v1/directory/users?q=orgfilt&organization_id=org-a", nil), 200)
		items := r.body["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != "u-orgfilt-member" {
			t.Fatalf("%s: the member must be found, got %v", stage, items)
		}
		all := e.must(e.do(alice, "GET", "/v1/directory/users?q=orgfilt", nil), 200)
		if n := len(all.body["items"].([]any)); n != 20 {
			t.Fatalf("%s: without the filter the limit applies: %d", stage, n)
		}
	}
	check("source")
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(31 * time.Second)
	alice = e.token("alice", nil)
	check("tables")
}

// POST /v1/admin/directory/sync is for administrators only and answers 202 with the run id; the worker's next
// step runs that same run. GET sync-runs is for administrators and auditors.
func TestDirectorySyncRequestAndRuns(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.must(e.do(e.token("alice", nil), "POST", "/v1/admin/directory/sync", nil), 403)
	e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "POST", "/v1/admin/directory/sync", nil), 403)

	admin := e.token("alice", []string{"plm-admin"})
	accepted := e.must(e.do(admin, "POST", "/v1/admin/directory/sync", nil), 202)
	id, _ := accepted.body["id"].(string)
	if id == "" || accepted.body["status"] != "REQUESTED" {
		t.Fatalf("202 must carry the run id: %v", accepted.body)
	}
	again := e.must(e.do(admin, "POST", "/v1/admin/directory/sync", nil), 202)
	if again.body["id"] != id {
		t.Fatal("a second request while one waits answers the waiting run")
	}

	ran, err := e.app.DirectorySync.RunDue(ctx, 10*time.Minute)
	if err != nil || ran == nil || ran.ID.String() != id || ran.Status != oapp.StatusSucceeded {
		t.Fatalf("the worker must run the requested run: %+v %v", ran, err)
	}

	for _, tok := range []string{e.token("auditor", []string{"plm-auditor"}), admin} {
		items := e.must(e.do(tok, "GET", "/v1/admin/directory/sync-runs", nil), 200).body["items"].([]any)
		first := items[0].(map[string]any)
		if first["id"] != id || first["status"] != "SUCCEEDED" {
			t.Fatalf("latest run: %v", first)
		}
	}
	e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/admin/directory/sync-runs", nil), 403)
	e.must(e.do(e.token("carol", nil), "GET", "/v1/admin/directory/sync-runs", nil), 403)
}

// A source that answers with no users (a wrong base DN reads as an empty result) is refused: the run fails as a
// mapping failure and no row is deactivated.
func TestDirectorySyncRefusesAnEmptyDirectory(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for id := range e.dir.Users {
		delete(e.dir.Users, id)
	}
	res, err := e.app.DirectorySync.Run(ctx)
	if err != nil || res.Status != oapp.StatusFailed || res.ErrorCode != organization.SyncMappingFailed {
		t.Fatalf("an empty directory must fail as mapping_failed: %+v %v", res, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE active"); n != 8 {
		t.Fatalf("no user may be deactivated by an empty answer: %d active", n)
	}
}

// The operations summary shows the last successful sync and the latest finished run's code.
func TestOperationsShowsDirectorySync(t *testing.T) {
	e := setup(t)
	auditor := e.token("auditor", []string{"plm-auditor"})
	before := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body["directory_sync"].(map[string]any)
	if before["last_succeeded_at"] != nil || before["age_seconds"] != nil {
		t.Fatalf("no sync yet: %v", before)
	}
	if _, err := e.app.DirectorySync.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(90 * time.Second)
	auditor = e.token("auditor", []string{"plm-auditor"})
	ok := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body["directory_sync"].(map[string]any)
	if ok["last_status"] != "SUCCEEDED" || ok["last_error_code"] != "" || ok["last_succeeded_at"] == nil {
		t.Fatalf("after a success: %v", ok)
	}
	if age := ok["age_seconds"].(float64); age < 90 {
		t.Fatalf("age must count from the last success: %v", age)
	}
	failing := &stubSource{Directory: e.dir, usersErr: &organization.SourceError{Code: organization.SyncTimeout,
		Err: kernel.Errf(kernel.CodeDependency, "timed out")}}
	if res, err := syncOn(e, failing).Run(context.Background()); err != nil || res.ErrorCode != organization.SyncTimeout {
		t.Fatalf("failing run: %+v %v", res, err)
	}
	auditor = e.token("auditor", []string{"plm-auditor"})
	bad := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body["directory_sync"].(map[string]any)
	if bad["last_status"] != "FAILED" || bad["last_error_code"] != "timeout" || bad["last_succeeded_at"] == nil {
		t.Fatalf("after a failure the code shows and the last success stays: %v", bad)
	}
}

// A username the source gives to a new entry after removing the old one, or two usernames swapped in one
// snapshot, sync in one run: only active usernames must be unique, checked at commit.
func TestDirectorySyncUsernameReuseAndSwap(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	delete(e.dir.Users, "u-carol")
	e.dir.Users["u-carol2"] = organization.User{ID: "u-carol2", Username: "carol", DisplayName: "Carol Two", OrgID: "org-a",
		DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: true}
	bob, dave := e.dir.Users["u-bob"], e.dir.Users["u-dave"]
	bob.Username, dave.Username = dave.Username, bob.Username
	e.dir.Users["u-bob"], e.dir.Users["u-dave"] = bob, dave
	r, err := e.app.DirectorySync.Run(ctx)
	if err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("reuse and swap must sync: %+v %v", r, err)
	}
	e.clock.Advance(31 * time.Second)
	if u, err := e.app.Directory.UserByUsername(ctx, "carol"); err != nil || u.ID != "u-carol2" || !u.Active {
		t.Fatalf("a reused username must name the new, active entry: %+v %v", u, err)
	}
	if u, err := e.app.Directory.UserByUsername(ctx, bob.Username); err != nil || u.ID != "u-bob" {
		t.Fatalf("swapped usernames must follow the source: %+v %v", u, err)
	}
}

// A run that would deactivate more than the allowed share of active users is refused with too_many_removals
// and changes nothing; raising the limit lets the same removal through.
func TestDirectorySyncBulkRemovalGuard(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	before := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE active")
	kept := 0
	for id := range e.dir.Users {
		if kept < 2 {
			kept++
			continue
		}
		delete(e.dir.Users, id)
	}
	r, err := e.app.DirectorySync.Run(ctx)
	if err != nil || r.Status != oapp.StatusFailed || r.ErrorCode != organization.SyncTooManyRemovals {
		t.Fatalf("a bulk removal must be refused: %+v %v", r, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE active"); n != before {
		t.Fatalf("a refused run must change nothing: %d active, want %d", n, before)
	}
	e.app.DirectorySync.MaxRemovedPercent = 100
	defer func() { e.app.DirectorySync.MaxRemovedPercent = 0 }()
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("a raised limit must let the removal through: %+v %v", r, err)
	}
}

// A source that lists organizations and users but no departments is refused: it would strip every user of
// their organization.
func TestDirectorySyncRefusesNoDepartments(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for id := range e.dir.Depts {
		delete(e.dir.Depts, id)
	}
	r, err := e.app.DirectorySync.Run(ctx)
	if err != nil || r.Status != oapp.StatusFailed || r.ErrorCode != organization.SyncMappingFailed {
		t.Fatalf("no departments must fail the run: %+v %v", r, err)
	}
}

// A partial read of the departments strips users of their organization without deactivating them: the guard
// counts those users too.
func TestDirectorySyncGuardCountsUsersLosingTheirOrganization(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.app.DirectorySync.Run(ctx); err != nil {
		t.Fatal(err)
	}
	delete(e.dir.Depts, "dept-a1")
	r, err := e.app.DirectorySync.Run(ctx)
	if err != nil || r.Status != oapp.StatusFailed || r.ErrorCode != organization.SyncTooManyRemovals {
		t.Fatalf("losing most users' organization must be refused: %+v %v", r, err)
	}
}

// In a small directory the floor allows any removal, so a source answering with other IDs (a wrong base DN or a
// mapping difference) would deactivate every user, the administrators included. Removing every active user is
// refused unless the limit is raised to 100.
func TestDirectorySyncRefusesRemovingEveryUser(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for id := range e.dir.Users {
		if id != "u-alice" && id != "u-bob" && id != "u-carol" {
			delete(e.dir.Users, id)
		}
	}
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	for _, name := range []string{"alice", "bob", "carol"} {
		old := e.dir.Users[kernel.ExternalRef("u-"+name)]
		delete(e.dir.Users, old.ID)
		old.ID = kernel.ExternalRef("other-" + name)
		e.dir.Users[old.ID] = old
	}
	r, err := e.app.DirectorySync.Run(ctx)
	if err != nil || r.ErrorCode != organization.SyncTooManyRemovals {
		t.Fatalf("a source with other IDs for every user must be refused: %+v %v", r, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users WHERE active AND id LIKE 'u-%'"); n != 3 {
		t.Fatalf("no user may be deactivated by a refused run: %d active", n)
	}
	e.app.DirectorySync.MaxRemovedPercent = 100
	defer func() { e.app.DirectorySync.MaxRemovedPercent = 0 }()
	if r, err := e.app.DirectorySync.Run(ctx); err != nil || r.Status != oapp.StatusSucceeded {
		t.Fatalf("a limit of 100 lets an intended replacement through: %+v %v", r, err)
	}
}
