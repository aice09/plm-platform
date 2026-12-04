// Package domain is the Resource Management bounded context (spec section 10,
// 18.3): project-linked resource requests that PLM submits to RMS and tracks
// until RMS reports the operation finished. RMS stays authoritative for
// allocation and lifecycle; PLM only records requests and projections.
package domain

import (
	"regexp"
	"slices"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "resource_request"

// Event types (published as plm.project.<type>.v1).
const (
	EvRequested     = "resource_requested"
	EvStatusChanged = "resource_request_status_changed"
)

// Status is the RMS operation status as PLM tracks it.
type Status string

const (
	Pending   Status = "PENDING"   // recorded by PLM, not yet accepted by RMS
	Running   Status = "RUNNING"   // accepted by RMS, operation in progress
	Succeeded Status = "SUCCEEDED" // RMS confirmed the allocation
	Failed    Status = "FAILED"    // RMS rejected it, or PLM gave up submitting
)

// Terminal reports whether no further transition is possible.
func (s Status) Terminal() bool { return s == Succeeded || s == Failed }

const (
	// MaxSubmitAttempts bounds submission retries; after that the request fails
	// explicitly instead of staying pending forever (spec 22.2 #9).
	MaxSubmitAttempts = 10
	// PollInterval is how often a running operation is polled.
	PollInterval = 30 * time.Second
	// MaxBackoff caps the exponential retry wait, as the webhook outbox does.
	MaxBackoff = time.Hour
	// StaleRunningAfter is the age after which a RUNNING operation is reported as
	// stale. Polling never gives up on its own, so this is the only signal.
	StaleRunningAfter = 24 * time.Hour

	maxRegion  = 64
	maxPurpose = 500
)

var resourceTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

// Input is what a requester asks for. Quantities are units; money is never involved.
type Input struct {
	ResourceType string
	Quantity     int64
	Region       string
	Purpose      string
}

// Validate checks the request without consulting RMS or the project.
func (in Input) Validate() error {
	if !resourceTypePattern.MatchString(in.ResourceType) {
		return kernel.Errf(kernel.CodeValidation, "resource_type must be 2-41 lowercase letters, digits or underscores")
	}
	if in.Quantity <= 0 {
		return kernel.Errf(kernel.CodeValidation, "quantity must be a positive integer")
	}
	if len(in.Region) > maxRegion {
		return kernel.Errf(kernel.CodeValidation, "region must be at most %d characters", maxRegion)
	}
	if len(in.Purpose) > maxPurpose {
		return kernel.Errf(kernel.CodeValidation, "purpose must be at most %d characters", maxPurpose)
	}
	return nil
}

// Request is one resource request of a project. The row is also the dispatch
// queue entry: NextAttemptAt, Attempts and LastError drive submission retries.
// Its ID is the idempotency key sent to RMS, so every retry is the same request.
type Request struct {
	ID            kernel.ID          `json:"id"`
	ProjectID     kernel.ID          `json:"project_id"`
	ResourceType  string             `json:"resource_type"`
	Quantity      int64              `json:"quantity"`
	Region        string             `json:"region"`
	Purpose       string             `json:"purpose"`
	RequestedBy   kernel.ExternalRef `json:"requested_by"`
	Status        Status             `json:"status"`
	OperationID   string             `json:"rms_operation_id"`
	FailureReason string             `json:"failure_reason"`
	Attempts      int                `json:"attempts"`
	LastError     string             `json:"last_error"`
	NextAttemptAt time.Time          `json:"next_attempt_at"`
	AcceptedAt    *time.Time         `json:"accepted_at,omitempty"`
	Version       int64              `json:"version"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`

	pending []kernel.Event
}

func (r *Request) PendingEvents() []kernel.Event { return r.pending }
func (r *Request) ClearEvents()                  { r.pending = nil }

// NewRequest validates the input and records the request as PENDING.
func NewRequest(projectID kernel.ID, in Input, m kernel.Meta) (*Request, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	r := &Request{ID: kernel.NewID(), ProjectID: projectID, ResourceType: in.ResourceType, Quantity: in.Quantity,
		Region: in.Region, Purpose: in.Purpose, RequestedBy: m.Actor.UserID, Status: Pending, NextAttemptAt: m.Now,
		Version: 1, CreatedAt: m.Now, UpdatedAt: m.Now}
	r.pending = append(r.pending, m.NewEvent(AggregateType, r.ID, projectID, EvRequested, map[string]any{
		"resource_type": in.ResourceType, "quantity": in.Quantity, "region": in.Region, "purpose": in.Purpose}))
	return r, nil
}

var allowed = map[Status][]Status{Pending: {Running, Failed}, Running: {Succeeded, Failed}}

func (r *Request) move(to Status, m kernel.Meta, reason string) error {
	if !slices.Contains(allowed[r.Status], to) {
		return kernel.Errf(kernel.CodeInvalidTransition, "resource request is %s and cannot become %s", r.Status, to)
	}
	from := r.Status
	r.Status = to
	r.touch(m.Now)
	r.pending = append(r.pending, m.NewEvent(AggregateType, r.ID, r.ProjectID, EvStatusChanged, map[string]any{
		"from": from, "to": to, "rms_operation_id": r.OperationID, "reason": reason}))
	return nil
}

func (r *Request) touch(now time.Time) { r.Version++; r.UpdatedAt = now }

// Accept records that RMS took the request and returned an operation ID.
func (r *Request) Accept(operationID string, m kernel.Meta) error {
	if operationID == "" {
		return kernel.Errf(kernel.CodeValidation, "RMS returned no operation id")
	}
	r.OperationID = operationID
	r.LastError = ""
	accepted := m.Now
	r.AcceptedAt = &accepted
	r.NextAttemptAt = m.Now // poll on the next worker pass
	return r.move(Running, m, "")
}

// Finish ends the request as SUCCEEDED or FAILED. Only RMS, or a permanent
// refusal, may end it; a transient error is never a failure (see Retry).
func (r *Request) Finish(to Status, reason string, m kernel.Meta) error {
	if !to.Terminal() {
		return kernel.Errf(kernel.CodeInvalidTransition, "%s is not a final status", to)
	}
	if to == Failed {
		if reason == "" {
			reason = "RMS reported no reason"
		}
		r.FailureReason = reason
	}
	r.LastError = ""
	return r.move(to, m, reason)
}

// Reschedule keeps a running operation for the next poll without an error.
func (r *Request) Reschedule(now time.Time) {
	r.NextAttemptAt = now.Add(PollInterval)
	r.LastError = ""
	r.touch(now)
}

// Retry records a transient error and waits with exponential backoff.
func (r *Request) Retry(err error, now time.Time) {
	r.Attempts++
	r.LastError = truncate(err.Error(), 500)
	r.NextAttemptAt = now.Add(Backoff(r.Attempts))
	r.touch(now)
}

// Exhausted reports whether submission has used up its retries.
func (r *Request) Exhausted() bool { return r.Attempts >= MaxSubmitAttempts }

// Backoff is the wait after the given number of failed attempts: 2^n seconds, capped.
func Backoff(attempts int) time.Duration {
	d := time.Duration(1<<min(attempts, 16)) * time.Second
	return min(d, MaxBackoff)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
