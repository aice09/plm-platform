package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

// sourceLockKey serializes directory source changes (a transaction lock). It differs from the sync lock.
const sourceLockKey = 7_311_602_121

// Source implements application.SourceStore over directory_source (one row).
type Source struct {
	DB *database.DB
}

var _ application.SourceStore = (*Source)(nil)

// Read returns the stored source, or nil when none is configured. With lock, it takes the source transaction
// lock first; a first write then waits for the write before it, so its "before" is never read as none in error.
func (s *Source) Read(ctx context.Context, lock bool) (*application.SourceRecord, error) {
	q := s.DB.Q(ctx)
	if lock {
		if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", sourceLockKey); err != nil {
			return nil, err
		}
	}
	var r application.SourceRecord
	var updatedBy []byte
	err := q.QueryRow(ctx, `SELECT mode, url, bind_dn, base_dn, ca_pem, password_ciphertext, password_key_id,
		updated_at, updated_by FROM directory_source WHERE id = 1`).
		Scan(&r.Mode, &r.URL, &r.BindDN, &r.BaseDN, &r.CAPEM, &r.PasswordCiphertext, &r.PasswordKeyID, &r.UpdatedAt, &updatedBy)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(updatedBy, &r.UpdatedBy); err != nil {
		return nil, err
	}
	return &r, nil
}

// Write replaces the stored source.
func (s *Source) Write(ctx context.Context, next application.SourceRecord) error {
	by, err := json.Marshal(next.UpdatedBy)
	if err != nil {
		return err
	}
	_, err = s.DB.Q(ctx).Exec(ctx, `INSERT INTO directory_source (id, mode, url, bind_dn, base_dn, ca_pem,
		password_ciphertext, password_key_id, updated_at, updated_by) VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET mode = EXCLUDED.mode, url = EXCLUDED.url, bind_dn = EXCLUDED.bind_dn,
		base_dn = EXCLUDED.base_dn, ca_pem = EXCLUDED.ca_pem, password_ciphertext = EXCLUDED.password_ciphertext,
		password_key_id = EXCLUDED.password_key_id, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
		next.Mode, next.URL, next.BindDN, next.BaseDN, next.CAPEM, next.PasswordCiphertext, next.PasswordKeyID,
		next.UpdatedAt, by)
	return database.MapError(err, "directory source")
}
