// Package alarm reports a revalidation run that the SHR-9 circuit breaker stopped: an error log line and a counter,
// as the other adapters do for drift.
package alarm

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var halted = prometheus.NewCounter(prometheus.CounterOpts{Name: "plm_sharing_revocations_halted_total",
	Help: "Revalidation runs stopped by the directory-presence circuit breaker (SHR-9)."})

func init() { prometheus.MustRegister(halted) }

// Logger logs each halted run at error level and counts it.
type Logger struct{ Log *slog.Logger }

// RevocationsHalted implements application.Alarm.
func (l Logger) RevocationsHalted(ctx context.Context, projectID kernel.ID, missing, total int) {
	halted.Inc()
	l.Log.ErrorContext(ctx, "sharing revocations halted: directory reads missing, no grant was revoked",
		"project_id", projectID, "missing", missing, "total", total)
}
