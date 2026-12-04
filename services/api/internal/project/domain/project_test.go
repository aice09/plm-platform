package domain

import (
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func meta(reason, approval string) kernel.Meta {
	return kernel.Meta{Actor: kernel.Actor{UserID: "u-initiator", OrgID: "org-a", DepartmentID: "dept-a1"},
		Now: t0, Reason: reason, ApprovalRef: approval}
}

func newProject(t *testing.T) *Project {
	t.Helper()
	p, err := Initiate(InitiateInput{Code: "PRJ-2026-0001", Name: "Atlas", Objective: "o", Justification: "j",
		Classification: "internal", OwnerOrgID: "org-a", PrimaryDeptID: "dept-a1", SponsorID: "u-sponsor", ManagerID: "u-pm"},
		"org-a", meta("", ""))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wantCode(t *testing.T, err error, c kernel.Code) {
	t.Helper()
	if kernel.CodeOf(err) != c {
		t.Fatalf("want %s, got %v", c, err)
	}
}

// Acceptance 1: provenance is captured and immutable.
func TestInitiateCapturesProvenance(t *testing.T) {
	p := newProject(t)
	o := p.State().Origin
	if o.InitiatorID != "u-initiator" || o.InitiatorOrgID != "org-a" || o.SponsorID != "u-sponsor" ||
		o.OriginalOwnerOrgID != "org-a" || o.OriginalPrimaryDept != "dept-a1" || o.OriginalManagerID != "u-pm" {
		t.Fatalf("origin not captured: %+v", o)
	}
	if p.Status() != Draft || len(p.PendingEvents()) != 1 || p.PendingEvents()[0].Type != EvCreated {
		t.Fatalf("unexpected initial state")
	}
	// handing over the manager keeps the original manager in provenance (acceptance 6)
	if err := p.ChangeResponsibility(RespManager, "u-pm2", meta("handover", "")); err != nil {
		t.Fatal(err)
	}
	if p.State().ManagerID != "u-pm2" || p.State().Origin.OriginalManagerID != "u-pm" {
		t.Fatal("manager history lost")
	}
}

func TestInitiateValidation(t *testing.T) {
	base := InitiateInput{Code: "PRJ-2026-0001", Name: "A", Objective: "o", Justification: "j",
		Classification: "INTERNAL", OwnerOrgID: "org-a", PrimaryDeptID: "d", SponsorID: "s"}
	cases := map[string]func(*InitiateInput){
		"bad code":     func(i *InitiateInput) { i.Code = "prj-1" },
		"no name":      func(i *InitiateInput) { i.Name = " " },
		"no objective": func(i *InitiateInput) { i.Objective = "" },
		"no sponsor":   func(i *InitiateInput) { i.SponsorID = "" },
		// which keys exist is the classification catalog's rule (application layer), so only the shape is checked here
		"bad class":       func(i *InitiateInput) { i.Classification = "top secret!" },
		"bad currency":    func(i *InitiateInput) { b := int64(5); i.OriginalBudgetMinor = &b; i.BudgetCurrency = "pesos" },
		"negative budget": func(i *InitiateInput) { b := int64(-1); i.OriginalBudgetMinor = &b; i.BudgetCurrency = "PHP" },
	}
	for name, mut := range cases {
		in := base
		mut(&in)
		if _, err := Initiate(in, "org-a", meta("", "")); kernel.CodeOf(err) != kernel.CodeValidation {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	if _, err := Initiate(base, "org-b", meta("", "")); kernel.CodeOf(err) != kernel.CodeValidation {
		t.Error("department of another organization must be refused")
	}
}

// Acceptance 2: submit, review, approve, activate.
func TestHappyLifecycle(t *testing.T) {
	p := newProject(t)
	steps := []struct {
		a        Action
		reason   string
		approval string
		want     Status
	}{
		{ActSubmit, "", "", Proposed}, {ActStartReview, "", "", UnderReview},
		{ActApprove, "", "APR-1", Approved}, {ActActivate, "", "", Active},
		{ActHold, "budget review", "", OnHold}, {ActResume, "", "", Active},
		{ActSuspend, "incident", "", Suspended}, {ActReinstate, "fixed", "APR-2", Active},
		{ActStartClosure, "done", "", Closing}, {ActClose, "accepted", "APR-3", Closed},
		{ActReopen, "phase 2", "APR-4", Active},
	}
	for _, s := range steps {
		if err := p.Apply(s.a, meta(s.reason, s.approval)); err != nil {
			t.Fatalf("%s: %v", s.a, err)
		}
		if p.Status() != s.want {
			t.Fatalf("%s: status %s, want %s", s.a, p.Status(), s.want)
		}
	}
	if p.State().Origin.ApprovalRef != "APR-1" {
		t.Fatal("first approval must stay in provenance")
	}
	if got := len(p.PendingEvents()); got != 1+len(steps) {
		t.Fatalf("want one event per change, got %d", got)
	}
}

func TestTransitionGuards(t *testing.T) {
	p := newProject(t)
	wantCode(t, p.Apply(ActActivate, meta("", "")), kernel.CodeInvalidTransition)
	_ = p.Apply(ActSubmit, meta("", ""))
	_ = p.Apply(ActStartReview, meta("", ""))
	wantCode(t, p.Apply(ActApprove, meta("", "")), kernel.CodeApprovalRequired)
	wantCode(t, p.Apply(ActReject, meta("", "")), kernel.CodeValidation) // reason required
	if err := p.Apply(ActReject, meta("not aligned", "")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, p.UpdateDetails(DetailsInput{Name: ptr("x")}, meta("", "")), kernel.CodeInvalidTransition)
	wantCode(t, p.Apply(ActMarkSplit, meta("r", "a")), kernel.CodeInvalidTransition)
	if err := p.Apply(ActArchive, meta("", "")); err != nil || p.Status() != Archived {
		t.Fatalf("archive: %v", err)
	}
}

func TestGovernanceFreeze(t *testing.T) {
	p := activeProject(t)
	wantCode(t, p.Freeze(meta("", "")), kernel.CodeValidation)
	if err := p.Freeze(meta("ownership dispute", "")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, p.ChangeResponsibility(RespManager, "x", meta("r", "")), kernel.CodeGovernanceFrozen)
	wantCode(t, p.Apply(ActStartClosure, meta("r", "")), kernel.CodeGovernanceFrozen)
	if err := p.Apply(ActSuspend, meta("dispute", "")); err != nil { // safe move stays allowed
		t.Fatal(err)
	}
	wantCode(t, p.Unfreeze(meta("", "")), kernel.CodeApprovalRequired)
	if err := p.Unfreeze(meta("", "APR-9")); err != nil || p.State().GovernanceFrozen {
		t.Fatal("unfreeze failed")
	}
}

func TestOwnershipAndDepartment(t *testing.T) {
	p := activeProject(t)
	wantCode(t, p.ChangePrimaryDepartment("dept-a2", "org-a", meta("", "")), kernel.CodeApprovalRequired)
	wantCode(t, p.ChangePrimaryDepartment("dept-b1", "org-b", meta("", "A")), kernel.CodeValidation)
	if err := p.ChangePrimaryDepartment("dept-a2", "org-a", meta("", "A")); err != nil {
		t.Fatal(err)
	}
	tr := kernel.NewID()
	wantCode(t, p.TransferOwnership("org-b", "dept-b1", "org-b", tr, meta("", "")), kernel.CodeApprovalRequired)
	if err := p.TransferOwnership("org-b", "dept-b1", "org-b", tr, meta("", "PTR")); err != nil {
		t.Fatal(err)
	}
	s := p.State()
	if s.OwnerOrgID != "org-b" || s.Origin.OriginalOwnerOrgID != "org-a" {
		t.Fatal("transfer must keep original owner")
	}
}

func TestUpdateDetailsIsIdempotent(t *testing.T) {
	p := newProject(t)
	p.ClearEvents()
	if err := p.UpdateDetails(DetailsInput{Name: ptr("Atlas")}, meta("", "")); err != nil || len(p.PendingEvents()) != 0 {
		t.Fatal("unchanged details must not record an event")
	}
	v := p.Version()
	_ = p.UpdateDetails(DetailsInput{Name: ptr("Atlas II")}, meta("", ""))
	if p.Version() != v+1 || len(p.PendingEvents()) != 1 {
		t.Fatal("change must bump version and record one event")
	}
}

func activeProject(t *testing.T) *Project {
	p := newProject(t)
	for _, s := range []struct {
		a Action
		r string
	}{{ActSubmit, ""}, {ActStartReview, "APR"}, {ActApprove, "APR"}, {ActActivate, ""}} {
		if err := p.Apply(s.a, meta("", s.r)); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func ptr(s string) *string { return &s }
