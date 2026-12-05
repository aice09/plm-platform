package http

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// SEC-38: the business write and the idempotency record commit together. A handler that wrote and then panicked,
// or failed with a server error, leaves neither; a refusal or a client error keeps its write-free answer.
func TestIdempotencyRecordCommitsWithTheWrite(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, "CREATE TABLE probe (n int)"); err != nil {
		t.Fatal(err)
	}
	s := &Server{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Auth: fixedAuth{}, DB: db}
	var mode atomic.Value
	mode.Store("")
	h := func(w http.ResponseWriter, r *http.Request, _ identity.Subject) error {
		if err := s.DB.Do(r.Context(), func(ctx context.Context) error {
			_, err := s.DB.Q(ctx).Exec(ctx, "INSERT INTO probe (n) VALUES (1)")
			return err
		}); err != nil {
			return err
		}
		switch mode.Load().(string) {
		case "panic":
			panic("boom after the write")
		case "server":
			return errors.New("boom")
		case "refuse": // committed refusal: the write stays, the 409 is replayed
			return &kernel.CommitErr{Err: kernel.Errf(kernel.CodeConflict, "refused")}
		case "invalid": // client error: the write rolls back, the 422 is replayed
			return kernel.Errf(kernel.CodeValidation, "invalid")
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
		return nil
	}
	ts := httptest.NewServer(s.observe(s.authed(h)))
	t.Cleanup(ts.Close)
	post := func(key string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/test", nil)
		req.Header.Set("Authorization", "Bearer t")
		req.Header.Set("Idempotency-Key", key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	count := func(q string) int {
		var n int
		if err := db.Pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	expect := func(res *http.Response, status int, what string) {
		t.Helper()
		if res.StatusCode != status {
			t.Fatalf("%s: want %d, got %d", what, status, res.StatusCode)
		}
	}

	mode.Store("panic")
	expect(post("k-panic"), http.StatusInternalServerError, "panic after write")
	if n := count("SELECT count(*) FROM probe"); n != 0 {
		t.Fatalf("a panicked write must roll back, probe rows %d", n)
	}
	if n := count("SELECT count(*) FROM idempotency_keys WHERE key='k-panic'"); n != 0 {
		t.Fatalf("a panicked request leaves no key, got %d", n)
	}

	mode.Store("server")
	expect(post("k-server"), http.StatusInternalServerError, "server failure")
	if n := count("SELECT count(*) FROM probe"); n != 0 {
		t.Fatalf("a 5xx write must roll back, probe rows %d", n)
	}

	mode.Store("invalid")
	expect(post("k-invalid"), http.StatusUnprocessableEntity, "client error")
	if n := count("SELECT count(*) FROM probe"); n != 0 {
		t.Fatalf("a 4xx write must roll back, probe rows %d", n)
	}
	expect(post("k-invalid"), http.StatusUnprocessableEntity, "replayed client error")

	mode.Store("refuse")
	expect(post("k-refuse"), http.StatusConflict, "refusal")
	if n := count("SELECT count(*) FROM probe"); n != 1 {
		t.Fatalf("a committed refusal keeps its write, probe rows %d", n)
	}
	r := post("k-refuse")
	expect(r, http.StatusConflict, "replayed refusal")
	if r.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatal("the refusal must be replayed, not re-run")
	}
	if n := count("SELECT count(*) FROM probe"); n != 1 {
		t.Fatalf("a replay must not write again, probe rows %d", n)
	}

	mode.Store("")
	expect(post("k-panic"), http.StatusCreated, "retry after panic")
	expect(post("k-ok"), http.StatusCreated, "success")
	r = post("k-ok")
	expect(r, http.StatusCreated, "replayed success")
	if r.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatal("the success must be replayed")
	}
	if n := count("SELECT count(*) FROM probe"); n != 3 {
		t.Fatalf("one write per successful key: want 3 probe rows, got %d", n)
	}
}
