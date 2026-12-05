// Package database provides the PostgreSQL pool, the transaction-scoped
// unit of work and the migrator. Adapters get a querier with Q(ctx), which
// joins the surrounding unit of work when there is one.
package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Querier is implemented by both *pgxpool.Pool and pgx.Tx.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type DB struct{ Pool *pgxpool.Pool }

func Open(ctx context.Context, url string, maxConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &DB{Pool: pool}, nil
}

type txKey struct{}

// Q returns the transaction bound to ctx, or the pool. A ctx from kernel.OutsideUnitOfWork still gets its
// transaction (one connection per request); repositories then skip FOR UPDATE (see Locking).
func (d *DB) Q(ctx context.Context) Querier {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return tx
	}
	return d.Pool
}

// Do implements kernel.UnitOfWork. Nested calls join the outer transaction with no savepoint: an inner error
// does not roll back the inner fn's writes by itself. A caller that swallows an inner error therefore commits
// that unit's partial writes when the outer unit commits. Return inner errors, or use kernel.CommitErr.
func (d *DB) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	var kept error // a CommitErr: committed, then returned to the caller
	err := pgx.BeginTxFunc(ctx, d.Pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		err := fn(context.WithValue(ctx, txKey{}, tx))
		if inner, ok := kernel.Committed(err); ok {
			kept = inner
			return nil
		}
		return err
	})
	// Deferred constraint triggers (23514) and deferred exclusion constraints (23P01) fire at COMMIT, which is
	// outside the adapters' MapError calls.
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23514" || pg.Code == "23P01") {
		return MapError(err, "change")
	}
	if err == nil && kept != nil {
		return kept
	}
	return err
}

var _ kernel.UnitOfWork = (*DB)(nil)

// MapError turns constraint violations into domain error codes.
func MapError(err error, what string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "40P01", "40001": // deadlock, serialization failure
			return contention(what)
		case "23505", "23P01": // unique, exclusion
			return kernel.Errf(kernel.CodeConflict, "%s conflicts with an existing record", what)
		case "23503", "23514":
			return kernel.Errf(kernel.CodeValidation, "%s violates a data rule (%s)", what, pg.ConstraintName)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return kernel.Errf(kernel.CodeNotFound, "%s not found", what)
	}
	return err
}

// MapContention turns a deadlock (40P01) or serialization failure (40001) into kernel.CodeRetryLater: the
// transaction was rolled back by Postgres, not by a bug, so a retry with the same request is safe. Other errors
// are returned unchanged.
func MapContention(err error, what string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001") {
		return contention(what)
	}
	return err
}

func contention(what string) error {
	return kernel.Errf(kernel.CodeRetryLater, "%s is busy with a concurrent change; retry the request", what)
}

// Migrate applies pending migrations in order under an advisory lock, so
// concurrent runs (several pods, a Job and an initContainer) are safe.
func Migrate(ctx context.Context, d *DB, files fs.FS, log *slog.Logger) (applied int, err error) {
	conn, err := d.Pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	const lockID = 7_311_602_119 // arbitrary, fixed for PLM
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return 0, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockID) //nolint:errcheck
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return 0, err
	}
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return 0, err
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&exists); err != nil {
			return applied, err
		}
		if exists {
			continue
		}
		sql, err := fs.ReadFile(files, name)
		if err != nil {
			return applied, err
		}
		err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("migration %s: %w", name, err)
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version)
			return err
		})
		if err != nil {
			return applied, err
		}
		log.Info("migration applied", "version", version)
		applied++
	}
	return applied, nil
}

// Locking reports whether a read on ctx should lock its rows: inside a transaction, unless the ctx comes from
// kernel.OutsideUnitOfWork (a request's pre-read, which must not change the lock order, SEC-38).
func (d *DB) Locking(ctx context.Context) bool {
	_, ok := ctx.Value(txKey{}).(pgx.Tx)
	return ok && !kernel.Outside(ctx)
}
