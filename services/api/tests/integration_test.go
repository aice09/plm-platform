// Package tests holds integration tests: the real HTTP adapter, application
// services and PostgreSQL schema, with a local OIDC key and the directory mock.
// They run when PLM_TEST_DATABASE_URL points at a disposable PostgreSQL.
package tests

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/bootstrap"
	"github.com/aice09/plm-platform/services/api/internal/identity/adapters/oidc"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/mock"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	transport "github.com/aice09/plm-platform/services/api/internal/transport/http"
	"github.com/aice09/plm-platform/services/api/migrations"
)

const issuer = "https://keycloak.test/realms/plm"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type env struct {
	t     *testing.T
	srv   *httptest.Server
	key   *rsa.PrivateKey
	dir   *mock.Directory
	db    *database.DB
	app   *bootstrap.App
	clock *clock
	auth  transport.Authenticator
}

// freshDB creates a throwaway database for one test and migrates it twice
// (the second run must be a no-op).
func freshDB(t *testing.T) *database.DB { return freshDBFrom(t, migrations.FS) }

// freshDBFrom is freshDB with a chosen migration set, for upgrade tests.
func freshDBFrom(t *testing.T, files fs.FS) *database.DB {
	base := os.Getenv("PLM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("PLM_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("plm_it_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgx.ParseConfig(base)
	url := strings.Replace(base, "/"+cfg.Database, "/"+name, 1)
	db, err := database.Open(ctx, url, 8)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if n, err := database.Migrate(ctx, db, files, log); err != nil || n == 0 {
		t.Fatalf("migrate: %d %v", n, err)
	}
	if n, err := database.Migrate(ctx, db, files, log); err != nil || n != 0 {
		t.Fatalf("second migrate must be a no-op: %d %v", n, err)
	}
	t.Cleanup(func() {
		db.Pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	return db
}

func setup(t *testing.T) *env { return setupOn(t, freshDB(t)) }

func setupOn(t *testing.T, db *database.DB) *env {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	dir := mock.New()
	add := func(u organization.User) { dir.Users[u.ID] = u }
	dir.Orgs["org-a"] = organization.Organization{ID: "org-a", Name: "Alpha", Active: true}
	dir.Orgs["org-b"] = organization.Organization{ID: "org-b", Name: "Beta", Active: true}
	for _, d := range []organization.Department{{ID: "dept-a1", OrgID: "org-a", Name: "R&D", Active: true},
		{ID: "dept-a2", OrgID: "org-a", Name: "Ops", Active: true}, {ID: "dept-b1", OrgID: "org-b", Name: "Lab", Active: true}} {
		dir.Depts[d.ID] = d
	}
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin", "approver", "auditor"} {
		add(organization.User{ID: kernel.ExternalRef("u-" + u), Username: u, DisplayName: u, OrgID: "org-a",
			DepartmentID: "dept-a1", Relationship: "INTERNAL", Active: true})
	}
	add(organization.User{ID: "u-ext", Username: "ext", Relationship: "EXTERNAL", Active: true, OrgID: "org-x"})
	c := &clock{t: time.Now().UTC().Truncate(time.Microsecond)}
	app := bootstrap.Wire(db, dir, c, "PRJ")
	verifier := gooidc.NewVerifier(issuer, &gooidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}},
		&gooidc.Config{ClientID: "plm-api", Now: c.Now})
	auth := oidc.NewWithVerifier(oidc.Config{Issuer: issuer, Audience: "plm-api", Authorized: []string{"plm-web"},
		TalaanClaim: "talaan_user"}, verifier, db, dir)
	cursors, _ := transport.NewCursorCodec("postgres://plm:test-only@localhost/plm")
	srv := httptest.NewServer(app.HTTPHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), auth, nil, cursors))
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, key: key, dir: dir, db: db, app: app, clock: c, auth: auth}
}

type tokenOpt func(map[string]any)

func (e *env) token(user string, roles []string, opts ...tokenOpt) string {
	sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: e.key}, nil)
	now := e.clock.Now()
	claims := map[string]any{"iss": issuer, "aud": "plm-api", "sub": "kc-" + user, "preferred_username": user,
		"exp": now.Add(5 * time.Minute).Unix(), "iat": now.Unix(), "realm_access": map[string]any{"roles": roles}}
	for _, o := range opts {
		o(claims)
	}
	raw, _ := jwt.Signed(sig).Claims(claims).Serialize()
	return raw
}

type resp struct {
	status int
	body   map[string]any
	header http.Header
}

func (e *env) do(tok, method, path string, body any, headers ...string) resp {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out := resp{status: res.StatusCode, header: res.Header, body: map[string]any{}}
	_ = json.NewDecoder(res.Body).Decode(&out.body)
	return out
}

// write sends a governed project write (PATCH, lifecycle action, responsibility change) with the project's
// current version as If-Match. The version is read from the database: approvers may decide a project they
// cannot read, so a GET as the caller is not a reliable source.
func (e *env) write(tok, method, path string, body any, headers ...string) resp {
	e.t.Helper()
	ref := strings.SplitN(strings.TrimPrefix(path, "/v1/projects/"), "/", 2)[0]
	var version int64
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT version FROM projects WHERE id::text=$1 OR code=$1`,
		ref).Scan(&version); err != nil {
		e.t.Fatalf("read version of %s: %v", ref, err)
	}
	return e.do(tok, method, path, body, append(headers, "If-Match", fmt.Sprintf(`"%d"`, version))...)
}

// approvalETag is the If-Match value for deciding or cancelling an approval: its version. An unknown approval has
// no version to compare; any value reaches the 404 that follows.
func (e *env) approvalETag(id string) string {
	e.t.Helper()
	var version int64
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT version FROM approvals WHERE id::text=$1`,
		id).Scan(&version); err != nil {
		return `"1"`
	}
	return fmt.Sprintf(`"%d"`, version)
}

// membershipETag is the If-Match value for a write to one membership: its current version.
func (e *env) membershipETag(id string) string {
	e.t.Helper()
	var version int64
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT version FROM project_members WHERE id::text=$1`,
		id).Scan(&version); err != nil {
		e.t.Fatalf("read version of membership %s: %v", id, err)
	}
	return fmt.Sprintf(`"%d"`, version)
}

// participationETag is the If-Match value for leaving a department: the version of its open participation.
// A department that is not open has no version to compare; any value reaches the 404 that follows.
func (e *env) participationETag(ref, dept string) string {
	e.t.Helper()
	var version int64
	err := e.db.Pool.QueryRow(context.Background(), `SELECT p.version FROM project_department_participation p
		JOIN projects j ON j.id = p.project_id WHERE (j.id::text=$1 OR j.code=$1) AND p.department_id=$2 AND p.valid_until IS NULL`,
		ref, dept).Scan(&version)
	if err != nil {
		return `"1"`
	}
	return fmt.Sprintf(`"%d"`, version)
}

func (e *env) must(r resp, status int) resp {
	e.t.Helper()
	if r.status != status {
		e.t.Fatalf("want %d, got %d: %v", status, r.status, r.body)
	}
	return r
}

func errCode(r resp) string {
	m, _ := r.body["error"].(map[string]any)
	s, _ := m["code"].(string)
	return s
}

func newProject(e *env, tok string) string {
	r := e.must(e.do(tok, "POST", "/v1/projects", map[string]any{"name": "Atlas", "objective": "map things",
		"justification": "needed", "classification": "INTERNAL", "owner_organization_id": "org-a",
		"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"}), 201)
	return r.body["id"].(string)
}

// Acceptance 1, 2, 6, 8 (rejected paths), 19, 20 and the approval separation of duties.
func TestProjectLifecycleThroughGovernance(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	approver := e.token("approver", []string{"plm-approver"})
	aliceApprover := e.token("alice", []string{"plm-approver"})

	id := newProject(e, alice)
	p := e.must(e.do(alice, "GET", "/v1/projects/"+id, nil), 404) // initiator alone holds no project role
	_ = p
	carol := e.token("carol", nil) // manager
	got := e.must(e.do(carol, "GET", "/v1/projects/"+id, nil), 200)
	if got.body["status"] != "DRAFT" || !strings.HasPrefix(got.body["code"].(string), "PRJ-") {
		t.Fatalf("unexpected project: %v", got.body)
	}
	origin := got.body["origin"].(map[string]any)
	if origin["initiator_id"] != "u-alice" || origin["original_owner_org_id"] != "org-a" || origin["sponsor_id"] != "u-bob" {
		t.Fatalf("provenance: %v", origin)
	}
	beforeSubmit := e.clock.Now()
	e.clock.Advance(time.Second)

	// clients can't patch protected fields
	e.must(e.write(carol, "PATCH", "/v1/projects/"+id, map[string]any{"status": "ACTIVE"}), 422)
	// approval cannot be shortcut by a lifecycle call
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/approve", nil), 409)

	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	// manager cannot approve (no approver role); initiator cannot approve (SoD)
	if r := e.write(carol, "POST", "/v1/projects/"+id+"/approve", nil); r.status != 403 && r.status != 404 {
		t.Fatalf("non-approver approved: %d", r.status)
	}
	carolApprover := e.token("carol", []string{"plm-approver"})
	r := e.write(carolApprover, "POST", "/v1/projects/"+id+"/approve", nil)
	if r.status != 403 { // carol submitted the proposal → requester
		t.Fatalf("requester approved own request: %d %v", r.status, r.body)
	}
	_ = aliceApprover
	// approver has no project role, so they act through the approval queue
	q := e.must(e.do(approver, "GET", "/v1/approvals?status=PENDING", nil), 200)
	items := q.body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("want 1 pending approval, got %v", q.body)
	}
	aid := items[0].(map[string]any)["id"].(string)
	e.must(e.do(e.token("alice", []string{"plm-approver"}), "POST", "/v1/approvals/"+aid+"/decision",
		map[string]any{"decision": "approve"}, "If-Match", e.approvalETag(aid)), 403) // initiator
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve", "reason": "fits strategy"}, "If-Match", e.approvalETag(aid)), 200)
	got = e.must(e.do(carol, "GET", "/v1/projects/"+id, nil), 200)
	if got.body["status"] != "APPROVED" || got.body["origin"].(map[string]any)["approval_ref"] != aid {
		t.Fatalf("not approved via governance: %v", got.body)
	}
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/activate", nil), 200)

	// manager handover keeps the original manager in provenance (acceptance 6)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/responsibilities",
		map[string]any{"responsibility": "manager", "user_id": "u-dave", "reason": "rotation"}), 200)
	got = e.must(e.do(e.token("dave", nil), "GET", "/v1/projects/"+id, nil), 200)
	if got.body["manager_id"] != "u-dave" || got.body["origin"].(map[string]any)["original_manager_id"] != "u-carol" {
		t.Fatalf("handover: %v", got.body)
	}
	e.must(e.do(carol, "GET", "/v1/projects/"+id, nil), 404) // carol lost access with the role

	// governed close: start closure, request, approve
	dave := e.token("dave", nil)
	e.must(e.write(dave, "POST", "/v1/projects/"+id+"/close", map[string]any{"reason": "done"}), 409)
	e.must(e.write(dave, "POST", "/v1/projects/"+id+"/start_closure", map[string]any{"reason": "delivered"}), 200)
	cr := e.must(e.do(dave, "POST", "/v1/projects/"+id+"/change-requests", map[string]any{"kind": "project.close", "reason": "all accepted"}), 201)
	e.must(e.do(approver, "POST", "/v1/approvals/"+cr.body["id"].(string)+"/decision", map[string]any{"decision": "approve"}, "If-Match", e.approvalETag(cr.body["id"].(string))), 200)
	got = e.must(e.do(dave, "GET", "/v1/projects/"+id, nil), 200)
	if got.body["status"] != "CLOSED" {
		t.Fatalf("close: %v", got.body["status"])
	}
	// closed is read-only, nothing deleted (acceptance 16)
	e.must(e.write(dave, "PATCH", "/v1/projects/"+id, map[string]any{"name": "x"}), 403)

	// point-in-time (acceptance 19)
	at := e.must(e.do(dave, "GET", "/v1/projects/"+id+"/history/at?timestamp="+beforeSubmit.Format(time.RFC3339Nano), nil), 200)
	if at.body["project"].(map[string]any)["status"] != "DRAFT" {
		t.Fatalf("history at: %v", at.body)
	}
	h := e.must(e.do(dave, "GET", "/v1/projects/"+id+"/history?limit=500", nil), 200)
	if n := len(h.body["items"].([]any)); n < 8 {
		t.Fatalf("history too short: %d", n)
	}
	// tamper-evidence and append-only journal (acceptance 20)
	aud := e.token("auditor", []string{"plm-auditor"})
	in := e.must(e.do(aud, "GET", "/v1/projects/"+id+"/integrity", nil), 200)
	if in.body["intact"] != true {
		t.Fatalf("chain broken: %v", in.body)
	}
	ctx := context.Background()
	if _, err := e.db.Pool.Exec(ctx, "UPDATE project_events SET reason='x' WHERE project_id=$1", id); err == nil {
		t.Fatal("journal must be append-only")
	}
	if _, err := e.db.Pool.Exec(ctx, "UPDATE project_origins SET initiator_id='u-x' WHERE project_id=$1", id); err == nil {
		t.Fatal("provenance must be immutable")
	}
	if _, err := e.db.Pool.Exec(ctx, "DELETE FROM projects WHERE id=$1", id); err == nil {
		t.Fatal("projects must never be deleted")
	}
	var outbox int
	_ = e.db.Pool.QueryRow(ctx, "SELECT count(*) FROM outbox o JOIN project_events e ON e.id=o.event_id WHERE e.project_id=$1", id).Scan(&outbox)
	if outbox != len(h.body["items"].([]any)) {
		t.Fatalf("every event needs an outbox row: %d vs %d", outbox, len(h.body["items"].([]any)))
	}
}

// Acceptance 4, 5, 14, 19, 23: membership, isolation, external collaborators and expiry.
func TestMembershipAndIsolation(t *testing.T) {
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	p1, p2 := newProject(e, alice), newProject(e, alice)

	// erin works in dept-a1 (the primary department) but is no member: no access (acceptance 5)
	erin := e.token("erin", nil)
	e.must(e.do(erin, "GET", "/v1/projects/"+p1, nil), 404)
	list := e.must(e.do(erin, "GET", "/v1/projects", nil), 200)
	if len(list.body["items"].([]any)) != 0 {
		t.Fatal("department membership must not reveal projects")
	}
	// one user in two projects (acceptance 4)
	for _, p := range []string{p1, p2} {
		e.must(e.do(carol, "POST", "/v1/projects/"+p+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 201)
	}
	e.must(e.do(carol, "POST", "/v1/projects/"+p1+"/members", map[string]any{"user_id": "u-erin", "role": "contributor"}), 409)
	if n := len(e.must(e.do(erin, "GET", "/v1/projects", nil), 200).body["items"].([]any)); n != 2 {
		t.Fatalf("erin should see 2 projects, sees %d", n)
	}
	// contributors cannot manage members or read history (acceptance 23)
	e.must(e.do(erin, "POST", "/v1/projects/"+p1+"/members", map[string]any{"user_id": "u-dave", "role": "contributor"}), 403)
	e.must(e.do(erin, "GET", "/v1/projects/"+p1+"/history", nil), 403)
	// carol manages p1 but sees nothing of a project she has no role in
	p3 := e.must(e.do(e.token("dave", nil), "POST", "/v1/projects", map[string]any{"name": "Other", "objective": "o",
		"justification": "j", "classification": "CONFIDENTIAL", "owner_organization_id": "org-a",
		"primary_department_id": "dept-a2", "sponsor_id": "u-dave"}), 201).body["id"].(string)
	for _, path := range []string{"", "/members", "/history", "/history/at?timestamp=" + e.clock.Now().Format(time.RFC3339)} {
		e.must(e.do(carol, "GET", "/v1/projects/"+p3+path, nil), 404)
	}

	// external collaborator: needs sponsor, expiry, approval (acceptance 14)
	until := e.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)
	e.must(e.do(carol, "POST", "/v1/projects/"+p1+"/members", map[string]any{"user_id": "u-ext", "role": "external_collaborator"}), 422)
	acc := e.must(e.do(carol, "POST", "/v1/projects/"+p1+"/members", map[string]any{"user_id": "u-ext",
		"role": "external_collaborator", "sponsor_id": "u-bob", "justification": "joint study", "valid_until": until}), 202)
	aid := acc.body["approval"].(map[string]any)["id"].(string)
	ext := e.token("ext", nil)
	e.must(e.do(ext, "GET", "/v1/projects/"+p1, nil), 404)
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", map[string]any{"decision": "approve"}, "If-Match", e.approvalETag(aid)), 200)
	e.must(e.do(ext, "GET", "/v1/projects/"+p1, nil), 200)
	e.must(e.do(ext, "GET", "/v1/projects/"+p1+"/members", nil), 403) // project.read only
	e.must(e.do(ext, "GET", "/v1/directory/users?q=al", nil), 403)

	beforeExpiry := e.clock.Now()
	e.clock.Advance(49 * time.Hour)
	if n, err := e.app.Members.ExpireDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	e.must(e.do(e.token("ext", nil), "GET", "/v1/projects/"+p1, nil), 404)
	var expired int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE topic='plm.project.member_expired.v1'`).Scan(&expired)
	if expired != 1 {
		t.Fatal("expiry must emit plm.project.member_expired.v1 for downstream revocation")
	}
	// membership at a past instant (acceptance 19)
	carol = e.token("carol", nil) // the earlier token expired with the clock
	past := e.must(e.do(carol, "GET", "/v1/projects/"+p1+"/members?at="+beforeExpiry.Format(time.RFC3339Nano), nil), 200)
	if n := len(past.body["items"].([]any)); n != 2 {
		t.Fatalf("want erin and ext at the past instant, got %d", n)
	}
}

// Acceptance 21 and 22: idempotency and token validation.
func TestIdempotencyAndTokens(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	body := map[string]any{"name": "Idem", "objective": "o", "justification": "j", "classification": "INTERNAL",
		"owner_organization_id": "org-a", "primary_department_id": "dept-a1", "sponsor_id": "u-bob"}
	r1 := e.must(e.do(alice, "POST", "/v1/projects", body, "Idempotency-Key", "k-1"), 201)
	r2 := e.must(e.do(alice, "POST", "/v1/projects", body, "Idempotency-Key", "k-1"), 201)
	if r1.body["id"] != r2.body["id"] || r2.header.Get("Idempotent-Replayed") != "true" {
		t.Fatal("replay must return the original response")
	}
	body["name"] = "Other"
	e.must(e.do(alice, "POST", "/v1/projects", body, "Idempotency-Key", "k-1"), 422)
	var n int
	_ = e.db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM projects").Scan(&n)
	if n != 1 {
		t.Fatalf("duplicate request created %d projects", n)
	}

	cases := map[string]string{
		"no token":     "",
		"garbage":      "not.a.jwt",
		"wrong aud":    e.token("alice", nil, func(c map[string]any) { c["aud"] = "other" }),
		"wrong issuer": e.token("alice", nil, func(c map[string]any) { c["iss"] = "https://evil" }),
		"expired":      e.token("alice", nil, func(c map[string]any) { c["exp"] = e.clock.Now().Add(-time.Minute).Unix() }),
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: other}, nil)
	forged, _ := jwt.Signed(sig).Claims(map[string]any{"iss": issuer, "aud": "plm-api", "sub": "kc-alice",
		"preferred_username": "alice", "exp": e.clock.Now().Add(time.Minute).Unix()}).Serialize()
	cases["bad signature"] = forged
	for name, tok := range cases {
		if r := e.do(tok, "GET", "/v1/projects", nil); r.status != 401 {
			t.Errorf("%s: want 401, got %d", name, r.status)
		}
	}
	// unknown directory user and the stable mapping of (iss, sub)
	e.must(e.do(e.token("mallory", nil), "GET", "/v1/projects", nil), 403)
	var linked string
	_ = e.db.Pool.QueryRow(context.Background(), "SELECT talaan_user_id FROM identity_links WHERE subject='kc-alice'").Scan(&linked)
	if linked != "u-alice" {
		t.Fatalf("identity link: %q", linked)
	}
	// the initiator holds no project role: the project is invisible to them
	e.must(e.do(alice, "POST", "/v1/projects/"+r1.body["id"].(string)+"/members", map[string]any{"user_id": "u-carol", "role": "owner"}), 404)
	// optimistic concurrency: a stale If-Match is refused
	bob := e.token("bob", nil) // sponsor
	pid := r1.body["id"].(string)
	e.must(e.do(bob, "PATCH", "/v1/projects/"+pid, map[string]any{"name": "Idem 2"}, "If-Match", `"1"`), 200)
	e.must(e.do(bob, "PATCH", "/v1/projects/"+pid, map[string]any{"name": "Idem 3"}, "If-Match", `"1"`), 412)
}

// Acceptance 13: department dissolution flags affected projects without rewriting ownership.
func TestDepartmentDissolution(t *testing.T) {
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	e.dir.DissolveDepartment("dept-a1")
	for range 2 { // second pass must not duplicate the finding
		res, err := e.app.Reconcile(context.Background())
		if err != nil || res.Drift != 1 || res.Projects != 1 {
			t.Fatalf("reconcile: %+v %v", res, err)
		}
	}
	var events int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM project_events WHERE project_id=$1
		AND type='directory_drift_detected'`, id).Scan(&events)
	if events != 1 {
		t.Fatalf("want one drift event, got %d", events)
	}
	got := e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200)
	if got.body["primary_department_id"] != "dept-a1" {
		t.Fatal("reconciliation must never rewrite ownership")
	}
}

// The project list applies the same ABAC rules as Get: an external member of a
// RESTRICTED project must not see it listed (code, name, owner) either.
func TestProjectListHidesRestrictedFromExternals(t *testing.T) {
	e := setup(t)
	alice := e.token("alice", nil)
	carol := e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	mk := func(name, class string) string {
		return e.must(e.do(alice, "POST", "/v1/projects", map[string]any{"name": name, "objective": "o",
			"justification": "j", "classification": class, "owner_organization_id": "org-a",
			"primary_department_id": "dept-a1", "sponsor_id": "u-bob", "manager_id": "u-carol"}), 201).body["id"].(string)
	}
	open, secret := mk("Open", "INTERNAL"), mk("Secret", "RESTRICTED")
	until := e.clock.Now().Add(48 * time.Hour).Format(time.RFC3339)
	for _, id := range []string{open, secret} {
		acc := e.must(e.do(carol, "POST", "/v1/projects/"+id+"/members", map[string]any{"user_id": "u-ext",
			"role": "external_collaborator", "sponsor_id": "u-bob", "justification": "study", "valid_until": until}), 202)
		e.must(e.do(approver, "POST", "/v1/approvals/"+acc.body["approval"].(map[string]any)["id"].(string)+"/decision",
			map[string]any{"decision": "approve"}, "If-Match", e.approvalETag(acc.body["approval"].(map[string]any)["id"].(string))), 200)
	}
	ext := e.token("ext", nil)
	e.must(e.do(ext, "GET", "/v1/projects/"+secret, nil), 404)
	items := e.must(e.do(ext, "GET", "/v1/projects", nil), 200).body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != open {
		t.Fatalf("external must list only the INTERNAL project, got %v", items)
	}
}
