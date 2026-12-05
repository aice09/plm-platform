package tests

import (
	"context"
	"reflect"
	"sort"
	"testing"
)

// The operations summary (UI-5, ADR-0022): counts only, for platform administrators and auditors.

var operationsKeys = []string{"commit", "directory_drift", "directory_sync", "generated_at", "outbox", "rms_dispatch",
	"sharing_notices_owed", "version"}

func TestOperationsSummaryRoles(t *testing.T) {
	e := setup(t)
	cases := []struct {
		name   string
		tok    string
		status int
	}{
		{"admin", e.token("alice", []string{"plm-admin"}), 200},
		{"auditor", e.token("auditor", []string{"plm-auditor"}), 200},
		{"approver", e.token("approver", []string{"plm-approver"}), 403},
		{"member", e.token("carol", nil), 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := e.do(c.tok, "GET", "/v1/admin/operations", nil)
			if r.status != c.status {
				t.Fatalf("want %d, got %d: %v", c.status, r.status, r.body)
			}
			if c.status != 200 {
				return
			}
			var keys []string
			for k := range r.body {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if !reflect.DeepEqual(keys, operationsKeys) {
				t.Fatalf("keys: got %v, want %v", keys, operationsKeys)
			}
			for _, section := range []string{"outbox", "rms_dispatch", "directory_drift", "directory_sync"} {
				if _, ok := r.body[section].(map[string]any); !ok {
					t.Fatalf("%s must be an object: %v", section, r.body[section])
				}
			}
		})
	}
}

func TestOperationsSummaryIsNotCached(t *testing.T) {
	e := setup(t)
	r := e.must(e.do(e.token("auditor", []string{"plm-auditor"}), "GET", "/v1/admin/operations", nil), 200)
	if got := r.header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control: got %q, want no-store", got)
	}
}

// opsNum reads one count from the summary body.
func opsNum(t *testing.T, body map[string]any, section, field string) float64 {
	t.Helper()
	s, ok := body[section].(map[string]any)
	if !ok {
		t.Fatalf("%s missing: %v", section, body)
	}
	n, ok := s[field].(float64)
	if !ok {
		t.Fatalf("%s.%s missing: %v", section, field, s)
	}
	return n
}

// The counts come from the database: a drift finding and an outbox row that fails change the summary.
func TestOperationsCountsFollowTheDatabase(t *testing.T) {
	e := setup(t)
	auditor := e.token("auditor", []string{"plm-auditor"})
	id := newProject(e, e.token("carol", nil)) // writes journal events and their outbox rows
	before := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body

	if _, err := e.db.Pool.Exec(context.Background(), `INSERT INTO directory_drift (kind, department_id, project_id, detected_at)
		VALUES ('dissolved', 'dept-a1', $1::uuid, now())`, id); err != nil {
		t.Fatal(err)
	}
	// Marking one undelivered row as failed stands in for an outbox insert: every journal event already has its row.
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE outbox SET last_error = 'test failure', attempts = 1
		WHERE id = (SELECT min(id) FROM outbox WHERE delivered_at IS NULL)`); err != nil {
		t.Fatal(err)
	}
	after := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body

	if d := opsNum(t, after, "directory_drift", "open") - opsNum(t, before, "directory_drift", "open"); d != 1 {
		t.Fatalf("directory_drift.open moved by %v, want 1", d)
	}
	if d := opsNum(t, after, "outbox", "failed") - opsNum(t, before, "outbox", "failed"); d != 1 {
		t.Fatalf("outbox.failed moved by %v, want 1", d)
	}
	if d := opsNum(t, after, "outbox", "pending") - opsNum(t, before, "outbox", "pending"); d != -1 {
		t.Fatalf("outbox.pending moved by %v, want -1 (the failed row leaves pending)", d)
	}
	if age := opsNum(t, after, "outbox", "oldest_pending_age_seconds"); age < 0 {
		t.Fatalf("oldest pending age is negative: %v", age)
	}
}

// When every undelivered outbox row has failed, nothing is pending: the oldest pending age is 0, not the age of
// a failed row (failed rows are counted under failed).
func TestOperationsOldestPendingAgeIgnoresFailedRows(t *testing.T) {
	e := setup(t)
	auditor := e.token("auditor", []string{"plm-auditor"})
	newProject(e, e.token("carol", nil))
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE outbox SET last_error = 'test failure', attempts = 1,
		created_at = now() - interval '1 hour' WHERE delivered_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	body := e.must(e.do(auditor, "GET", "/v1/admin/operations", nil), 200).body
	if n := opsNum(t, body, "outbox", "pending"); n != 0 {
		t.Fatalf("outbox.pending = %v, want 0", n)
	}
	if age := opsNum(t, body, "outbox", "oldest_pending_age_seconds"); age != 0 {
		t.Fatalf("oldest pending age with only failed rows = %v, want 0", age)
	}
	if n := opsNum(t, body, "outbox", "failed"); n < 1 {
		t.Fatalf("outbox.failed = %v, want at least 1", n)
	}
}
