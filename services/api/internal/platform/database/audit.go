package database

import (
	"context"
	"encoding/json"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Audit appends an administrative change to admin_audit in the caller's
// transaction. The table is append-only; corrections are new entries.
func (d *DB) Audit(ctx context.Context, e kernel.AuditEntry) error {
	before, err := json.Marshal(e.Before)
	if err != nil {
		return err
	}
	after, err := json.Marshal(e.After)
	if err != nil {
		return err
	}
	actor, _ := json.Marshal(e.Actor)
	_, err = d.Q(ctx).Exec(ctx, `INSERT INTO admin_audit (occurred_at, actor, action, target, reason, before_state,
		after_state, correlation_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		e.OccurredAt, actor, e.Action, e.Target, e.Reason, before, after, e.CorrelationID)
	return err
}

var _ kernel.Auditor = (*DB)(nil)
