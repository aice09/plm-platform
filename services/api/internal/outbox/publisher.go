// Package outbox delivers journal events recorded in the transactional outbox
// to subscribed consumers as signed HTTP webhooks (ADR-0003). Delivery is
// at-least-once; consumers deduplicate by event id (the envelope "id").
package outbox

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

var (
	pending = prometheus.NewGauge(prometheus.GaugeOpts{Name: "plm_outbox_pending", Help: "Undelivered outbox events."})
	oldest  = prometheus.NewGauge(prometheus.GaugeOpts{Name: "plm_outbox_oldest_pending_seconds",
		Help: "Age of the oldest undelivered outbox event."})
	failures = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_outbox_delivery_failures_total",
		Help: "Failed webhook delivery attempts."})
	delivered = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_outbox_delivered_total", Help: "Delivered outbox events."})
)

func init() { prometheus.MustRegister(pending, oldest, failures, delivered) }

type Publisher struct {
	DB      *database.DB
	URLs    []string
	Secret  []byte
	Client  *http.Client
	Log     *slog.Logger
	Batch   int
	MaxWait time.Duration // cap of the exponential backoff
}

// Sign returns the signature header value: t=<unix>,v1=<hex hmac(secret, t.body)>.
func Sign(secret []byte, ts int64, body []byte) string {
	m := hmac.New(sha256.New, secret)
	fmt.Fprintf(m, "%d.", ts)
	m.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(m.Sum(nil)))
}

// RunOnce delivers one batch; it returns how many events were handled.
func (p *Publisher) RunOnce(ctx context.Context) (int, error) {
	n := 0
	err := p.DB.Do(ctx, func(ctx context.Context) error {
		rows, err := p.DB.Q(ctx).Query(ctx, `SELECT id, event_id::text, topic, payload, attempts FROM outbox
			WHERE delivered_at IS NULL AND available_at <= now() ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, p.Batch)
		if err != nil {
			return err
		}
		type item struct {
			id       int64
			eventID  string
			topic    string
			body     []byte
			attempts int
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.eventID, &it.topic, &it.body, &it.attempts); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		for _, it := range items {
			if err := p.deliver(ctx, it.eventID, it.topic, it.body); err != nil {
				failures.Inc()
				wait := min(time.Duration(1<<min(it.attempts, 16))*time.Second, p.MaxWait)
				if _, err2 := p.DB.Q(ctx).Exec(ctx, `UPDATE outbox SET attempts=attempts+1, last_error=$2,
					available_at=now()+$3::interval WHERE id=$1`, it.id, truncate(err.Error(), 500), wait.String()); err2 != nil {
					return err2
				}
				p.Log.WarnContext(ctx, "outbox delivery failed", "event_id", it.eventID, "attempt", it.attempts+1, "err", err)
				continue
			}
			if _, err := p.DB.Q(ctx).Exec(ctx, `UPDATE outbox SET delivered_at=now(), attempts=attempts+1, last_error='' WHERE id=$1`, it.id); err != nil {
				return err
			}
			delivered.Inc()
			n++
		}
		return nil
	})
	return n, err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// deliver posts to every subscriber; with none configured, events are
// considered delivered (they stay in the journal for later replay).
func (p *Publisher) deliver(ctx context.Context, eventID, topic string, body []byte) error {
	for _, u := range p.URLs {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		if err != nil {
			cancel()
			return err
		}
		req.Header.Set("Content-Type", "application/cloudevents+json")
		req.Header.Set("X-PLM-Event-Id", eventID)
		req.Header.Set("X-PLM-Event-Type", topic)
		req.Header.Set("X-PLM-Signature", Sign(p.Secret, time.Now().Unix(), body))
		resp, err := p.Client.Do(req)
		cancel()
		if err != nil {
			return fmt.Errorf("%s: %w", u, err)
		}
		resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("%s answered %s", u, strconv.Itoa(resp.StatusCode))
		}
	}
	return nil
}

// Measure updates the backlog gauges.
func (p *Publisher) Measure(ctx context.Context) error {
	var count int64
	var age float64
	err := p.DB.Pool.QueryRow(ctx, `SELECT count(*), COALESCE(EXTRACT(EPOCH FROM now()-min(created_at)),0)
		FROM outbox WHERE delivered_at IS NULL`).Scan(&count, &age)
	if err == nil {
		pending.Set(float64(count))
		oldest.Set(age)
	}
	return err
}
