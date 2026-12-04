package domain

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func meta(at time.Time, ref string) kernel.Meta {
	return kernel.Meta{Actor: kernel.Actor{UserID: "u-carol"}, Now: at, Reason: "budget", ApprovalRef: ref}
}

func change(amount int64, base int) Change {
	return Change{AmountMinor: amount, Currency: "EUR", BaseVersion: base, ImpactAssessment: "covers phase 2"}
}

func TestValidCurrency(t *testing.T) {
	for code, want := range map[string]bool{"EUR": true, "PHP": true, "eur": false, "EURO": false, "EU": false, "E1R": false, "": false} {
		if got := ValidCurrency(code); got != want {
			t.Errorf("ValidCurrency(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestOriginate(t *testing.T) {
	pid := kernel.NewID()
	cases := []struct {
		name string
		c    Change
		m    kernel.Meta
		code kernel.Code
	}{
		{"original budget", change(100000, 0), meta(t0, "appr-1"), ""},
		{"amount must be positive", change(0, 0), meta(t0, "appr-1"), kernel.CodeValidation},
		{"amount cannot be negative", change(-5, 0), meta(t0, "appr-1"), kernel.CodeValidation},
		{"currency must be ISO shape", Change{AmountMinor: 5, Currency: "usd", ImpactAssessment: "x"}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"impact assessment is required", Change{AmountMinor: 5, Currency: "EUR"}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"reason is required", change(5, 0), kernel.Meta{Now: t0, ApprovalRef: "appr-1"}, kernel.CodeValidation},
		{"approval is required", change(5, 0), meta(t0, ""), kernel.CodeApprovalRequired},
		{"no budget yet means base 0", change(5, 3), meta(t0, "appr-1"), kernel.CodeConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := Originate(pid, tc.c, tc.m)
			if got := kernel.CodeOf(err); got != tc.code {
				t.Fatalf("code = %q, want %q (err %v)", got, tc.code, err)
			}
			if err != nil {
				return
			}
			if len(b.Versions) != 1 || b.Versions[0].Kind != KindOriginal || b.Versions[0].VersionNo != 1 {
				t.Fatalf("want one ORIGINAL version 1, got %+v", b.Versions)
			}
			if len(b.PendingEvents()) != 1 || b.PendingEvents()[0].Type != EvBudgetChanged {
				t.Fatalf("want one budget_changed event, got %d", len(b.PendingEvents()))
			}
		})
	}
}

func TestReviseAddsVersionAndKeepsHistory(t *testing.T) {
	pid := kernel.NewID()
	b, err := Originate(pid, change(100000, 0), meta(t0, "appr-1"))
	if err != nil {
		t.Fatal(err)
	}
	b.ClearEvents()
	t1 := t0.Add(time.Hour)
	if err := b.Revise(change(120000, 1), meta(t1, "appr-2")); err != nil {
		t.Fatalf("revise: %v", err)
	}
	if b.Current().VersionNo != 2 || b.Current().Kind != KindRevised || b.Current().AmountMinor != 120000 {
		t.Fatalf("current = %+v", b.Current())
	}
	if b.Versions[0].AmountMinor != 100000 {
		t.Fatal("the original version must not be rewritten")
	}
	if b.Version != 2 {
		t.Fatalf("aggregate version = %d, want 2", b.Version)
	}
	// point in time: before the revision only the original is in effect
	if got := b.VersionsAt(t0.Add(time.Minute)); len(got) != 1 || got[0].AmountMinor != 100000 {
		t.Fatalf("VersionsAt before revision = %+v", got)
	}
	if got := b.VersionsAt(t1); len(got) != 2 {
		t.Fatalf("VersionsAt at revision = %d versions, want 2", len(got))
	}
	if got := b.VersionsAt(t0.Add(-time.Second)); len(got) != 0 {
		t.Fatalf("VersionsAt before the budget existed = %d versions, want 0", len(got))
	}
}

func TestReviseRules(t *testing.T) {
	base, err := Originate(kernel.NewID(), change(100000, 0), meta(t0, "appr-1"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		c    Change
		code kernel.Code
	}{
		{"stale base version is refused", change(120000, 0), kernel.CodeConflict},
		{"future base version is refused", change(120000, 2), kernel.CodeConflict},
		{"same amount is not a change", change(100000, 1), kernel.CodeValidation},
		{"currency is fixed", Change{AmountMinor: 5, Currency: "PHP", BaseVersion: 1, ImpactAssessment: "x"}, kernel.CodeValidation},
		{"non-positive amount", change(0, 1), kernel.CodeValidation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := *base
			b.Versions = append([]BudgetVersion(nil), base.Versions...)
			if got := kernel.CodeOf(b.Revise(tc.c, meta(t0, "appr-2"))); got != tc.code {
				t.Fatalf("code = %q, want %q", got, tc.code)
			}
			if b.Current().AmountMinor != 100000 || len(b.Versions) != 1 {
				t.Fatal("a refused revision must not change the budget")
			}
		})
	}
}

func line(cc string, dept string, bp int) Line {
	return Line{CostCenter: cc, OrganizationID: "org-a", DepartmentID: kernel.ExternalRef(dept), BasisPoints: bp}
}

func TestNewPlan(t *testing.T) {
	cases := []struct {
		name  string
		lines []Line
		m     kernel.Meta
		code  kernel.Code
	}{
		{"two lines total 100%", []Line{line("CC-100", "dept-a1", 6000), line("CC-200", "dept-a2", 4000)}, meta(t0, "appr-1"), ""},
		{"a line can take all of it", []Line{line("CC-100", "dept-a1", 10000)}, meta(t0, "appr-1"), ""},
		{"no lines", nil, meta(t0, "appr-1"), kernel.CodeValidation},
		{"total below 100%", []Line{line("CC-100", "dept-a1", 9999)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"total above 100%", []Line{line("CC-100", "dept-a1", 6000), line("CC-200", "dept-a2", 5000)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"share below 1 basis point", []Line{line("CC-100", "dept-a1", 0), line("CC-200", "dept-a2", 10000)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"share above 100%", []Line{line("CC-100", "dept-a1", 10001)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"cost center required", []Line{line("  ", "dept-a1", 10000)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"cost center max 64", []Line{line(string(make([]byte, 65)), "dept-a1", 10000)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"department required", []Line{{CostCenter: "CC-1", OrganizationID: "org-a", BasisPoints: 10000}}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"same cost center and department twice", []Line{line("CC-1", "dept-a1", 5000), line("CC-1", "dept-a1", 5000)}, meta(t0, "appr-1"), kernel.CodeValidation},
		{"same cost center, other department is fine", []Line{line("CC-1", "dept-a1", 5000), line("CC-1", "dept-a2", 5000)}, meta(t0, "appr-1"), ""},
		{"reason required", []Line{line("CC-1", "dept-a1", 10000)}, kernel.Meta{Now: t0, ApprovalRef: "appr-1"}, kernel.CodeValidation},
		{"approval required", []Line{line("CC-1", "dept-a1", 10000)}, meta(t0, ""), kernel.CodeApprovalRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewPlan(kernel.NewID(), tc.lines, tc.m)
			if got := kernel.CodeOf(err); got != tc.code {
				t.Fatalf("code = %q, want %q (err %v)", got, tc.code, err)
			}
			if err == nil && len(p.PendingEvents()) != 1 {
				t.Fatalf("want one event, got %d", len(p.PendingEvents()))
			}
		})
	}
}

func TestNewPlanLineCap(t *testing.T) {
	// n lines whose shares total 10000; any remainder goes on the first line.
	lines := func(n int) []Line {
		out := make([]Line, n)
		for i := range out {
			out[i] = line(fmt.Sprintf("CC-%d", i), "dept-a1", 10000/n)
		}
		out[0].BasisPoints += 10000 - (10000/n)*n
		return out
	}
	if _, err := NewPlan(kernel.NewID(), lines(MaxLinesPerPlan), meta(t0, "appr-1")); err != nil {
		t.Fatalf("%d lines must be allowed: %v", MaxLinesPerPlan, err)
	}
	_, err := NewPlan(kernel.NewID(), lines(MaxLinesPerPlan+1), meta(t0, "appr-1"))
	if kernel.CodeOf(err) != kernel.CodeValidation || !strings.Contains(err.Error(), "at most 50 lines") {
		t.Fatalf("%d lines must be refused by the cap, got %v", MaxLinesPerPlan+1, err)
	}
}
