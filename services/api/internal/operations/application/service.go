// Package application is the operations summary: backlog and status counts for administrators and auditors.
// It returns counts only, never rows or identities.
package application

import (
	"context"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Build is the build information the server logs at startup.
type Build struct {
	Version string
	Commit  string
}

// Counts are the figures the store reads in one pass. OldestPending is the creation time of the oldest
// pending (not failed) outbox row, zero when none is pending.
type Counts struct {
	OutboxPending      int64
	OutboxFailed       int64
	OldestPending      time.Time
	RMSPending         int64
	RMSFailed          int64
	DriftOpen          int64
	SharingNoticesOwed int64
}

// Store is the outbound port that reads the counts.
type Store interface {
	Counts(ctx context.Context) (Counts, error)
}

// Service builds the operations summary for a caller allowed to see it.
type Service struct {
	Store Store
	Build Build
	Clock kernel.Clock
}

type Outbox struct {
	Pending                 int64 `json:"pending"`
	Failed                  int64 `json:"failed"`
	OldestPendingAgeSeconds int64 `json:"oldest_pending_age_seconds"`
}

type RMSDispatch struct {
	Pending int64 `json:"pending"`
	Failed  int64 `json:"failed"`
}

type DirectoryDrift struct {
	Open int64 `json:"open"`
}

// Summary is the body of GET /v1/admin/operations.
type Summary struct {
	Version            string         `json:"version"`
	Commit             string         `json:"commit"`
	Outbox             Outbox         `json:"outbox"`
	RMSDispatch        RMSDispatch    `json:"rms_dispatch"`
	DirectoryDrift     DirectoryDrift `json:"directory_drift"`
	SharingNoticesOwed int64          `json:"sharing_notices_owed"`
	GeneratedAt        time.Time      `json:"generated_at"`
}

// Summary returns the operations counts to an active auditor or administrator.
func (s *Service) Summary(ctx context.Context, sub identity.Subject) (Summary, error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return Summary{}, err
	}
	c, err := s.Store.Counts(ctx)
	if err != nil {
		return Summary{}, err
	}
	now := s.Clock.Now()
	var age int64
	if d := now.Sub(c.OldestPending); !c.OldestPending.IsZero() && d > 0 {
		age = int64(d.Seconds())
	}
	return Summary{
		Version:            s.Build.Version,
		Commit:             s.Build.Commit,
		Outbox:             Outbox{Pending: c.OutboxPending, Failed: c.OutboxFailed, OldestPendingAgeSeconds: age},
		RMSDispatch:        RMSDispatch{Pending: c.RMSPending, Failed: c.RMSFailed},
		DirectoryDrift:     DirectoryDrift{Open: c.DriftOpen},
		SharingNoticesOwed: c.SharingNoticesOwed,
		GeneratedAt:        now,
	}, nil
}
