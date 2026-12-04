package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var t0 = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func meta(at time.Time) kernel.Meta {
	return kernel.Meta{Actor: kernel.Actor{UserID: "u-carol"}, Now: at}
}

func TestInputValidation(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		ok   bool
	}{
		{"valid", Input{ResourceType: "gpu_node", Quantity: 2}, true},
		{"empty type", Input{ResourceType: "", Quantity: 1}, false},
		{"upper case type", Input{ResourceType: "GPU", Quantity: 1}, false},
		{"zero quantity", Input{ResourceType: "storage", Quantity: 0}, false},
		{"negative quantity", Input{ResourceType: "storage", Quantity: -3}, false},
		{"long region", Input{ResourceType: "storage", Quantity: 1, Region: string(make([]byte, 65))}, false},
		{"long purpose", Input{ResourceType: "storage", Quantity: 1, Purpose: string(make([]byte, 501))}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if err != nil && kernel.CodeOf(err) != kernel.CodeValidation {
				t.Fatalf("want validation code, got %v", kernel.CodeOf(err))
			}
		})
	}
}

func TestRequestLifecycle(t *testing.T) {
	r, err := NewRequest(kernel.NewID(), Input{ResourceType: "storage", Quantity: 5}, meta(t0))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != Pending || len(r.PendingEvents()) != 1 || r.PendingEvents()[0].Type != EvRequested {
		t.Fatalf("new request must be PENDING with one requested event: %+v", r.Status)
	}
	if err := r.Finish(Succeeded, "", meta(t0)); kernel.CodeOf(err) != kernel.CodeInvalidTransition {
		t.Fatalf("PENDING must not jump to SUCCEEDED, got %v", err)
	}
	if err := r.Accept("", meta(t0)); kernel.CodeOf(err) != kernel.CodeValidation {
		t.Fatalf("accept needs an operation id, got %v", err)
	}
	if err := r.Accept("op-1", meta(t0)); err != nil || r.Status != Running {
		t.Fatalf("accept: %v status=%s", err, r.Status)
	}
	if err := r.Finish(Succeeded, "", meta(t0)); err != nil || r.Status != Succeeded {
		t.Fatalf("finish: %v status=%s", err, r.Status)
	}
	if err := r.Finish(Failed, "late", meta(t0)); kernel.CodeOf(err) != kernel.CodeInvalidTransition {
		t.Fatalf("terminal status must be immutable, got %v", err)
	}
}

func TestFailedRequiresReason(t *testing.T) {
	r, _ := NewRequest(kernel.NewID(), Input{ResourceType: "storage", Quantity: 1}, meta(t0))
	if err := r.Finish(Failed, "", meta(t0)); err != nil {
		t.Fatal(err)
	}
	if r.FailureReason == "" || r.Status != Failed {
		t.Fatalf("FAILED must carry a reason: %+v", r)
	}
}

func TestRetryBackoffAndExhaustion(t *testing.T) {
	r, _ := NewRequest(kernel.NewID(), Input{ResourceType: "storage", Quantity: 1}, meta(t0))
	r.Retry(errors.New("rms down"), t0)
	if r.Attempts != 1 || r.NextAttemptAt != t0.Add(2*time.Second) || r.LastError != "rms down" || r.Status != Pending {
		t.Fatalf("first retry: %+v", r)
	}
	for i := 0; i < MaxSubmitAttempts-1; i++ {
		r.Retry(errors.New("rms down"), t0)
	}
	if !r.Exhausted() {
		t.Fatalf("want exhausted after %d attempts", r.Attempts)
	}
}

func TestBackoffIsCapped(t *testing.T) {
	cases := []struct {
		attempts int
		want     time.Duration
	}{{0, time.Second}, {1, 2 * time.Second}, {5, 32 * time.Second}, {30, MaxBackoff}}
	for _, c := range cases {
		if got := Backoff(c.attempts); got != c.want {
			t.Errorf("Backoff(%d) = %s, want %s", c.attempts, got, c.want)
		}
	}
}

func TestCompareDetectsDrift(t *testing.T) {
	project := kernel.NewID()
	req := kernel.NewID()
	local := []Resource{
		{RMSResourceID: "res-same", ResourceType: "storage", Quantity: 5, Status: "ALLOCATED", RequestID: &req},
		{RMSResourceID: "res-gone", ResourceType: "storage", Quantity: 1, Status: "ALLOCATED"},
		{RMSResourceID: "res-moved", ResourceType: "gpu_node", Quantity: 2, Status: "ALLOCATED", RequestID: &req},
	}
	remote := []Resource{
		{RMSResourceID: "res-same", ResourceType: "storage", Quantity: 5, Status: "ALLOCATED"},
		{RMSResourceID: "res-moved", ResourceType: "gpu_node", Quantity: 2, Status: "SUSPENDED"},
		{RMSResourceID: "res-extra", ResourceType: "storage", Quantity: 3, Status: "ALLOCATED"},
	}
	drift, refresh := Compare(project, local, remote, t0)

	kinds := map[string]string{}
	for _, d := range drift {
		kinds[d.RMSResourceID] = d.Kind
	}
	want := map[string]string{"res-gone": DriftMissingInRMS, "res-moved": DriftStateMismatch, "res-extra": DriftUnknownToPLM}
	if len(drift) != len(want) {
		t.Fatalf("drift = %v, want %v", kinds, want)
	}
	for id, kind := range want {
		if kinds[id] != kind {
			t.Errorf("%s: got %q, want %q", id, kinds[id], kind)
		}
	}
	if len(refresh) != 1 || refresh[0].RMSResourceID != "res-moved" || refresh[0].Status != "SUSPENDED" ||
		refresh[0].RequestID == nil || refresh[0].ProjectID != project {
		t.Fatalf("refresh must carry the RMS state and keep the request link: %+v", refresh)
	}
}

func TestCompareIdenticalStatesReportNothing(t *testing.T) {
	project := kernel.NewID()
	r := []Resource{{RMSResourceID: "res-1", ResourceType: "storage", Quantity: 1, Status: "ALLOCATED"}}
	drift, refresh := Compare(project, r, r, t0)
	if len(drift) != 0 || len(refresh) != 0 {
		t.Fatalf("no drift expected: %v %v", drift, refresh)
	}
}
