package tests

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"testing"
	"testing/fstest"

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
	e.must(e.do(carol, "POST", "/v1/projects/"+id+"/submit", nil), 200)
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

	// Tampering below plays the attacker who can bypass the append-only trigger but not recompute hashes.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE project_events DISABLE TRIGGER project_events_append_only")
	// Make the last (v2) event carry reason 'a|b', approval_ref '' with a valid hash.
	exec("UPDATE project_events SET reason='a|b', approval_ref='' WHERE id=$1", last)
	exec("UPDATE project_events e SET hash=plm_event_hash(e) WHERE id=$1", last)
	intact(true)
	v1Hash := func() []byte {
		var h []byte
		_ = e.db.Pool.QueryRow(ctx, "SELECT plm_event_hash_v1(e) FROM project_events e WHERE id=$1", last).Scan(&h)
		return h
	}
	before := v1Hash()
	exec("UPDATE project_events SET reason='a', approval_ref='b|' WHERE id=$1", last) // F-2 shift
	if !bytes.Equal(before, v1Hash()) {
		t.Fatal("test premise: the v1 hash should not see the separator shift")
	}
	intact(false)
	exec("UPDATE project_events SET reason='a|b', approval_ref='' WHERE id=$1", last)
	intact(true)

	for _, tamper := range []string{
		"UPDATE project_events SET correlation_id='forged' WHERE id=$1", // not hashed by v1
		"UPDATE project_events SET effective_at=effective_at+interval '1 day' WHERE id=$1",
		"UPDATE project_events SET snapshot='{\"status\":\"ACTIVE\"}' WHERE id=$1",
		"UPDATE project_events SET causation_id='forged' WHERE id=$1",
	} {
		var keep map[string]any
		_ = e.db.Pool.QueryRow(ctx, `SELECT jsonb_build_object('c',correlation_id,'e',effective_at,'s',snapshot,'k',causation_id)
			FROM project_events WHERE id=$1`, last).Scan(&keep)
		exec(tamper, last)
		intact(false)
		exec(`UPDATE project_events SET correlation_id=$2::jsonb->>'c', effective_at=($2::jsonb->>'e')::timestamptz, snapshot=$2::jsonb->'s',
			causation_id=$2::jsonb->>'k' WHERE id=$1`, last, keep)
		intact(true)
	}

	// downgrade: relabel the v2 event as v1 and recompute its v1 hash
	exec("UPDATE project_events e SET hash_version=1, hash=plm_event_hash_v1(e) WHERE id=$1", last)
	intact(false)
}
