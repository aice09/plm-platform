package http

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/migrations"
)

type fixedAuth struct{}

func (fixedAuth) Authenticate(context.Context, string) (identity.Subject, error) {
	return identity.Subject{UserID: "u-alice"}, nil
}

// openTestDB creates a throwaway database migrated with the production migrations. Skipped without PLM_TEST_DATABASE_URL.
func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	base := os.Getenv("PLM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("PLM_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("plm_idem_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgx.ParseConfig(base)
	db, err := database.Open(ctx, strings.Replace(base, "/"+cfg.Database, "/"+name, 1), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Migrate(ctx, db, migrations.FS, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	return db
}

// SEC-23: a handler that panics must not leave its idempotency key in progress; the retry runs the handler again.
func TestPanickingHandlerReleasesIdempotencyKey(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	s := &Server{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Auth: fixedAuth{}, DB: db}
	panics := true
	h := func(w http.ResponseWriter, _ *http.Request, _ identity.Subject) error {
		if panics {
			panic("boom")
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
		return nil
	}
	ts := httptest.NewServer(s.observe(s.authed(h)))
	t.Cleanup(ts.Close)
	post := func() int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/test", nil)
		req.Header.Set("Authorization", "Bearer t")
		req.Header.Set("Idempotency-Key", "k-panic")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	if got := post(); got != http.StatusInternalServerError {
		t.Fatalf("panicking request: want 500, got %d", got)
	}
	var rows int
	if err := db.Pool.QueryRow(ctx, "SELECT count(*) FROM idempotency_keys WHERE key='k-panic'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("the panicked request left %d idempotency row(s)", rows)
	}
	panics = false
	if got := post(); got != http.StatusCreated {
		t.Fatalf("retry after panic: want 201, got %d (a stuck key answers 409)", got)
	}
}
