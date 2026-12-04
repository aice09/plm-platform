package domain

import (
	"reflect"
	"testing"
)

func statusOf(items []ChecklistItem, key string) CheckStatus {
	for _, it := range items {
		if it.Key == key {
			return it.Status
		}
	}
	return ""
}

func TestEvaluateClosureRules(t *testing.T) {
	cases := []struct {
		name    string
		facts   ClosureFacts
		key     string
		want    CheckStatus
		blocked []string
	}{
		{"resources not checked when RMS is off", ClosureFacts{}, "resources", CheckNotChecked, nil},
		{"open request fails", ClosureFacts{ResourcesChecked: true, OpenResourceRequests: 1}, "resources", CheckFail, []string{"resources"}},
		{"allocated resource fails", ClosureFacts{ResourcesChecked: true, ProjectedResources: 2}, "resources", CheckFail, []string{"resources"}},
		{"no resources pass", ClosureFacts{ResourcesChecked: true}, "resources", CheckPass, nil},
		{"active membership fails", ClosureFacts{ActiveMemberships: 1}, "access_and_grants", CheckFail, []string{"access_and_grants"}},
		{"external grant fails", ClosureFacts{ActiveMemberships: 1, ActiveExternalMemberships: 1}, "access_and_grants", CheckFail, []string{"access_and_grants"}},
		{"no access passes", ClosureFacts{}, "access_and_grants", CheckPass, nil},
		{"pending approval fails", ClosureFacts{PendingApprovals: 1}, "pending_approvals", CheckFail, []string{"pending_approvals"}},
		{"no pending approval passes", ClosureFacts{}, "pending_approvals", CheckPass, nil},
		{"deliverables are manual", ClosureFacts{}, "deliverables", CheckManual, nil},
		{"commitments are manual", ClosureFacts{}, "commitments", CheckManual, nil},
		{"retention is manual", ClosureFacts{}, "retention_legal_hold", CheckManual, nil},
		{"backup is manual", ClosureFacts{}, "backup_snapshot", CheckManual, nil},
		{"obligations are manual", ClosureFacts{}, "contractual_obligations", CheckManual, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items := EvaluateClosure(c.facts)
			if got := statusOf(items, c.key); got != c.want {
				t.Fatalf("%s: want %s, got %s", c.key, c.want, got)
			}
			blocked := BlockingKeys(items)
			if len(c.blocked) == 0 {
				if len(blocked) != 0 {
					t.Fatalf("nothing should block: %v", blocked)
				}
				return
			}
			if !reflect.DeepEqual(blocked, c.blocked) {
				t.Fatalf("blocking: want %v, got %v", c.blocked, blocked)
			}
		})
	}
}

// Manual and not-checked items never refuse a close, even when the facts are unknown.
func TestNonBlockingStatusesNeverBlock(t *testing.T) {
	for _, it := range EvaluateClosure(ClosureFacts{}) {
		if it.Status == CheckFail {
			t.Fatalf("no facts must not fail %s", it.Key)
		}
	}
	if got := BlockingKeys(EvaluateClosure(ClosureFacts{})); len(got) != 0 {
		t.Fatalf("unknown or manual facts must not block: %v", got)
	}
}

func TestReasonsCountItems(t *testing.T) {
	items := EvaluateClosure(ClosureFacts{ResourcesChecked: true, OpenResourceRequests: 1, ProjectedResources: 3})
	for _, it := range items {
		if it.Key == "resources" && it.Reason != "1 open resource request, 3 allocated resources; no disposition is recorded for them" {
			t.Fatalf("reason: %q", it.Reason)
		}
	}
}
