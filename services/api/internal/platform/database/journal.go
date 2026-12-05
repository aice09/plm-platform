package database

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// TopicOf names the integration event published for a domain event.
// Approval events keep their own namespace; everything else is plm.project.*.
func TopicOf(ev kernel.Event) string {
	return fmt.Sprintf("plm.project.%s.v%d", ev.Type, ev.SchemaVersion)
}

// Envelope is the published integration event (CloudEvents-compatible fields).
type Envelope struct {
	ID            string         `json:"id"`
	Type          string         `json:"type"`
	Source        string         `json:"source"`
	SpecVersion   string         `json:"specversion"`
	Time          time.Time      `json:"time"`
	Subject       string         `json:"subject"`
	CorrelationID string         `json:"correlation_id,omitempty"`
	Data          map[string]any `json:"data"`
}

// Append writes events to the journal and the outbox in the caller's
// transaction (ctx must carry a unit of work). snapshot, when non-nil, is the
// project state after the events, used for point-in-time reconstruction.
func (d *DB) Append(ctx context.Context, events []kernel.Event, snapshot any) error {
	if len(events) == 0 {
		return nil
	}
	q := d.Q(ctx)
	var snap []byte
	if snapshot != nil {
		var err error
		if snap, err = json.Marshal(snapshot); err != nil {
			return err
		}
	}
	for _, ev := range events {
		actor, _ := json.Marshal(ev.Actor)
		payload, err := json.Marshal(ev.Payload)
		if err != nil {
			return fmt.Errorf("event payload: %w", err)
		}
		if _, err := q.Exec(ctx, `INSERT INTO project_events (id, project_id, aggregate_type, aggregate_id, type,
			schema_version, actor, occurred_at, effective_at, reason, approval_ref, correlation_id, causation_id,
			correction_of, payload, snapshot) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			ev.ID, ev.ProjectID, ev.AggregateType, ev.AggregateID, ev.Type, ev.SchemaVersion, actor, ev.OccurredAt,
			ev.EffectiveAt, ev.Reason, ev.ApprovalRef, ev.CorrelationID, ev.CausationID, ev.CorrectionOf, payload, nullJSON(snap)); err != nil {
			return MapError(err, "event")
		}
		env := Envelope{ID: ev.ID.String(), Type: TopicOf(ev), Source: "plm", SpecVersion: "1.0", Time: ev.OccurredAt,
			Subject: ev.ProjectID.String(), CorrelationID: ev.CorrelationID, Data: map[string]any{
				"project_id": ev.ProjectID, "aggregate_type": ev.AggregateType, "aggregate_id": ev.AggregateID,
				"actor": ev.Actor, "effective_at": ev.EffectiveAt, "reason": ev.Reason, "approval_ref": ev.ApprovalRef,
				"payload": ev.Payload}}
		body, err := json.Marshal(env)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO outbox (event_id, topic, payload) VALUES ($1,$2,$3)`, ev.ID, env.Type, body); err != nil {
			return err
		}
	}
	return nil
}

// EventRecordedSince reports whether the project's journal holds an event of typ, occurred after since,
// whose payload names the same blocking items (CLS-6: refusals are coalesced per reason within a window).
func (d *DB) EventRecordedSince(ctx context.Context, projectID kernel.ID, typ string, blocking []string, since time.Time) (bool, error) {
	b, err := json.Marshal(blocking)
	if err != nil {
		return false, err
	}
	var found bool
	err = d.Q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_events WHERE project_id=$1 AND type=$2
		AND occurred_at > $3 AND payload->'blocking' = $4::jsonb)`, projectID, typ, since, b).Scan(&found)
	return found, err
}

func nullJSON(b []byte) any {
	if b == nil {
		return nil
	}
	return b
}

const eventCols = `seq, id, project_id, aggregate_type, aggregate_id, type, schema_version, actor, occurred_at,
	effective_at, reason, approval_ref, correlation_id, causation_id, correction_of, payload`

func scanEvent(row interface{ Scan(...any) error }) (kernel.Event, int64, error) {
	var ev kernel.Event
	var seq int64
	var actor, payload []byte
	if err := row.Scan(&seq, &ev.ID, &ev.ProjectID, &ev.AggregateType, &ev.AggregateID, &ev.Type, &ev.SchemaVersion,
		&actor, &ev.OccurredAt, &ev.EffectiveAt, &ev.Reason, &ev.ApprovalRef, &ev.CorrelationID, &ev.CausationID,
		&ev.CorrectionOf, &payload); err != nil {
		return ev, 0, err
	}
	_ = json.Unmarshal(actor, &ev.Actor)
	var p any
	_ = json.Unmarshal(payload, &p)
	ev.Payload = p
	return ev, seq, nil
}

// ProjectEvents pages a project's journal, oldest first; the cursor is the last seq.
func (d *DB) ProjectEvents(ctx context.Context, projectID kernel.ID, cursor string, limit int) (kernel.Page[kernel.Event], error) {
	after, _ := strconv.ParseInt(cursor, 10, 64)
	rows, err := d.Q(ctx).Query(ctx, `SELECT `+eventCols+` FROM project_events WHERE project_id=$1 AND seq > $2 ORDER BY seq LIMIT $3`,
		projectID, after, limit+1)
	if err != nil {
		return kernel.Page[kernel.Event]{}, err
	}
	defer rows.Close()
	page := kernel.Page[kernel.Event]{Items: []kernel.Event{}}
	var last int64
	for rows.Next() {
		ev, seq, err := scanEvent(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			page.NextCursor = strconv.FormatInt(last, 10)
			break
		}
		page.Items, last = append(page.Items, ev), seq
	}
	return page, rows.Err()
}

func (d *DB) Event(ctx context.Context, id kernel.ID) (kernel.Event, error) {
	ev, _, err := scanEvent(d.Q(ctx).QueryRow(ctx, `SELECT `+eventCols+` FROM project_events WHERE id=$1`, id))
	return ev, MapError(err, "event")
}

// VerifyChain recomputes a project's hash chain with the same SQL function the insert trigger
// uses (plm_event_hash, migration 0007); it returns the first broken event id, if any. A version-1
// event after a version-2 one counts as broken: hash versions only move forward.
func (d *DB) VerifyChain(ctx context.Context, projectID kernel.ID) (broken *kernel.ID, checked int, err error) {
	rows, err := d.Q(ctx).Query(ctx, `SELECT e.id,
		e.hash = plm_event_hash(e)
		AND e.prev_hash IS NOT DISTINCT FROM lag(e.hash) OVER w
		AND e.hash_version >= coalesce(max(e.hash_version) OVER (w ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 1)
		FROM project_events e WHERE e.project_id=$1 WINDOW w AS (ORDER BY e.seq) ORDER BY e.seq`, projectID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id kernel.ID
		var ok bool
		if err := rows.Scan(&id, &ok); err != nil {
			return nil, checked, err
		}
		checked++
		if !ok && broken == nil {
			broken = &id
		}
	}
	return broken, checked, rows.Err()
}
