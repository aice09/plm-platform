package tests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/migrations"
)

// migrationsBefore is the embedded migration set without the files from version `stop` on.
func migrationsBefore(t *testing.T, stop string) fs.FS {
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, n := range names {
		if n < stop {
			b, _ := fs.ReadFile(migrations.FS, n)
			out[n] = &fstest.MapFile{Data: b}
		}
	}
	return out
}

// SEC-6: events written before 0007 keep verifying with the v1 hash, new events use v2, and v2 catches
// what v1 missed: text moved across the '|' separator, unhashed columns and a version downgrade.
func TestJournalHashV2(t *testing.T) {
	ctx := context.Background()
	e := setupOn(t, freshDBFrom(t, migrationsBefore(t, "0007")))
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	aud := e.token("auditor", []string{"plm-auditor"})
	id := newProject(e, alice)
	intact := func(want bool) {
		t.Helper()
		r := e.must(e.do(aud, "GET", "/v1/projects/"+id+"/integrity", nil), 200)
		if r.body["intact"] != want {
			t.Fatalf("intact: want %v, got %v", want, r.body)
		}
	}

	// upgrade in place, then append under v2
	if n, err := database.Migrate(ctx, e.db, migrations.FS, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n == 0 {
		t.Fatalf("upgrade: %d %v", n, err)
	}
	intact(true)
	e.must(e.write(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	intact(true)
	var v1, v2 int
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE hash_version=1), count(*) FILTER (WHERE hash_version=2)
		FROM project_events WHERE project_id=$1`, id).Scan(&v1, &v2); err != nil || v1 == 0 || v2 < 2 {
		t.Fatalf("want both versions in one chain: v1=%d v2=%d %v", v1, v2, err)
	}

	// a writer cannot choose v1
	var last string
	_ = e.db.Pool.QueryRow(ctx, `SELECT id FROM project_events WHERE project_id=$1 ORDER BY seq DESC LIMIT 1`, id).Scan(&last)
	var ver int
	_ = e.db.Pool.QueryRow(ctx, `SELECT hash_version FROM project_events WHERE id=$1`, last).Scan(&ver)
	if ver != 2 {
		t.Fatalf("new event hash_version %d", ver)
	}

	// Each tamper runs in a transaction that is rolled back, playing an attacker who can bypass the
	// append-only trigger but does not recompute the chain.
	var mid, first string
	_ = e.db.Pool.QueryRow(ctx, `SELECT id FROM project_events WHERE project_id=$1 AND hash_version=2 ORDER BY seq LIMIT 1`, id).Scan(&mid)
	_ = e.db.Pool.QueryRow(ctx, `SELECT id FROM project_events WHERE project_id=$1 ORDER BY seq LIMIT 1`, id).Scan(&first)
	errRollback := errors.New("rollback")
	broken := func(stmts ...string) bool {
		t.Helper()
		var b *kernel.ID
		err := e.db.Do(ctx, func(ctx context.Context) error {
			q := e.db.Q(ctx)
			if _, err := q.Exec(ctx, "ALTER TABLE project_events DISABLE TRIGGER project_events_append_only"); err != nil {
				return err
			}
			for _, st := range stmts {
				if _, err := q.Exec(ctx, st, last, mid, first); err != nil {
					return err
				}
			}
			var err error
			b, _, err = e.db.VerifyChain(ctx, mustID(t, id))
			if err != nil {
				return err
			}
			return errRollback
		})
		if !errors.Is(err, errRollback) {
			t.Fatalf("%v: %v", stmts, err)
		}
		return b != nil
	}
	const where = " WHERE id=$1 AND $2::uuid IS NOT NULL AND $3::uuid IS NOT NULL"
	// F-2 shift: give the last (v2) event reason 'a|b' with a valid hash, then move the '|'.
	setAB := []string{"UPDATE project_events SET reason='a|b', approval_ref=''" + where,
		"UPDATE project_events e SET hash=plm_event_hash(e)" + where}
	if broken(setAB...) {
		t.Fatal("re-hashed last event must verify")
	}
	shift := "UPDATE project_events SET reason='a', approval_ref='b|'" + where
	var same bool
	if err := e.db.Do(ctx, func(ctx context.Context) error {
		q := e.db.Q(ctx)
		_, _ = q.Exec(ctx, "ALTER TABLE project_events DISABLE TRIGGER project_events_append_only")
		for _, st := range setAB {
			if _, err := q.Exec(ctx, st, last, mid, first); err != nil {
				return err
			}
		}
		var h1 []byte
		_ = q.QueryRow(ctx, "SELECT plm_event_hash_v1(e) FROM project_events e WHERE id=$1", last).Scan(&h1)
		if _, err := q.Exec(ctx, shift, last, mid, first); err != nil {
			return err
		}
		_ = q.QueryRow(ctx, "SELECT plm_event_hash_v1(e) = $2 FROM project_events e WHERE id=$1", last, h1).Scan(&same)
		return errRollback
	}); !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	if !same {
		t.Fatal("test premise: the v1 hash should not see the separator shift")
	}
	if !broken(append(setAB, shift)...) {
		t.Fatal("v2 must catch the separator shift")
	}

	for _, set := range []string{
		"seq=seq+1000", "aggregate_type=aggregate_type||'x'", "aggregate_id=gen_random_uuid()", "type=type||'x'",
		"schema_version=schema_version+1", `actor=actor||'{"x":1}'`, "occurred_at=occurred_at+interval '1 microsecond'",
		"effective_at=effective_at+interval '1 day'", "reason=reason||'x'", "approval_ref=approval_ref||'x'",
		"correlation_id='forged'", "causation_id='forged'", "correction_of=$3", `payload=payload||'{"x":1}'`,
		`snapshot='{"status":"ACTIVE"}'`, "snapshot=NULL", "snapshot='null'::jsonb",
		"hash_version=1, hash=plm_event_hash_v1(e)", // single-row downgrade
	} {
		if !broken("UPDATE project_events e SET " + set + where) {
			t.Errorf("tamper not detected: %s", set)
		}
	}
	// SQL NULL and JSON null are different snapshots
	if !broken("UPDATE project_events SET snapshot=NULL"+where, "UPDATE project_events e SET hash=plm_event_hash(e)"+where,
		"UPDATE project_events SET snapshot='null'::jsonb"+where) {
		t.Error("snapshot NULL -> JSON null not detected")
	}
	// a mid-chain prev_hash change
	if !broken("UPDATE project_events SET prev_hash=sha256('x') WHERE id=$2 AND $1::uuid IS NOT NULL AND $3::uuid IS NOT NULL") {
		t.Error("mid-chain prev_hash change not detected")
	}

	// A writer cannot pick v1, and the hash does not depend on the session's TimeZone or DateStyle.
	if err := e.db.Do(ctx, func(ctx context.Context) error {
		q := e.db.Q(ctx)
		if _, err := q.Exec(ctx, "SET LOCAL TimeZone='Pacific/Chatham'; SET LOCAL DateStyle='German, DMY'"); err != nil {
			return err
		}
		if b, _, err := e.db.VerifyChain(ctx, mustID(t, id)); err != nil || b != nil {
			return fmt.Errorf("verify under another time zone: %v %v", b, err)
		}
		_, err := q.Exec(ctx, `INSERT INTO project_events (id, project_id, aggregate_type, aggregate_id, type, schema_version,
			actor, occurred_at, effective_at, payload, hash_version, hash) VALUES (gen_random_uuid(), $1, 'project', $1, 'probe', 1,
			'{}', now(), now(), '{}', 1, '\x00')`, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT hash_version FROM project_events WHERE project_id=$1 ORDER BY seq DESC LIMIT 1`, id).Scan(&ver); err != nil || ver != 2 {
		t.Fatalf("direct v1 insert must be stored as v2: %d %v", ver, err)
	}
	intact(true)
}

// v2 must hash every column but hash. A new column fails here until it is added to plm_event_hash_v2
// (in a new hash version) or listed as deliberately unhashed.
func TestJournalHashCoversEveryColumn(t *testing.T) {
	db := freshDB(t)
	var cols []string
	if err := db.Pool.QueryRow(context.Background(), `SELECT array_agg(attname::text ORDER BY attnum) FROM pg_attribute
		WHERE attrelid='project_events'::regclass AND attnum > 0 AND NOT attisdropped`).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	want := []string{"seq", "id", "project_id", "aggregate_type", "aggregate_id", "type", "schema_version", "actor",
		"occurred_at", "effective_at", "reason", "approval_ref", "correlation_id", "causation_id", "correction_of",
		"payload", "snapshot", "prev_hash", "hash", "hash_version"}
	if strings.Join(cols, ",") != strings.Join(want, ",") {
		t.Fatalf("project_events columns changed; update plm_event_hash_v2 and this list:\n got %v\nwant %v", cols, want)
	}
}

// SEC-29: seq must follow the per-project lock order. T2 holds the project lock (as a writer that locked
// first), T1 inserts and waits, T2 inserts and commits, then T1 finishes. If seq were drawn before the lock,
// T1's lower seq would link to T2's later row and the chain would read as broken.
func TestJournalSeqFollowsLock(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	id := newProject(e, e.token("alice", nil))
	ins := `INSERT INTO project_events (id, project_id, aggregate_type, aggregate_id, type, schema_version, actor,
		occurred_at, effective_at, payload) VALUES (gen_random_uuid(), $1, 'project', $1, 'probe', 1, '{}', now(), now(), '{}')`
	t2, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer t2.Rollback(ctx) //nolint:errcheck
	if _, err := t2.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := e.db.Pool.Exec(ctx, ins, id); done <- err }()
	for waiting := false; !waiting; {
		time.Sleep(10 * time.Millisecond)
		_ = e.db.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype='advisory' AND NOT granted)").Scan(&waiting)
	}
	if _, err := t2.Exec(ctx, ins, id); err != nil {
		t.Fatal(err)
	}
	if err := t2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if b, n, err := e.db.VerifyChain(ctx, mustID(t, id)); err != nil || b != nil {
		t.Fatalf("chain broken by lock-order race at %v (%d checked): %v", b, n, err)
	}
}
