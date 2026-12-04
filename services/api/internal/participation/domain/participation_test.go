package domain

import (
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var t0 = time.Date(2030, 1, 10, 9, 0, 0, 0, time.UTC)

func meta(now time.Time) kernel.Meta {
	return kernel.Meta{Actor: kernel.Actor{UserID: "u-carol"}, Now: now, Reason: "joins the design"}
}

func base() JoinInput {
	return JoinInput{ProjectID: kernel.NewID(), PrimaryDeptID: "dept-a1", OwnerOrgID: "org-a",
		DepartmentID: "dept-a2", OrganizationID: "org-a", Purpose: "testing"}
}

func wantCode(t *testing.T, err error, want kernel.Code) {
	t.Helper()
	if got := kernel.CodeOf(err); got != want {
		t.Fatalf("want %s, got %q (%v)", want, got, err)
	}
}

func TestJoinSameOrganization(t *testing.T) {
	p, err := Join(base(), meta(t0))
	if err != nil {
		t.Fatal(err)
	}
	if !p.ValidFrom.Equal(t0) || p.ValidUntil != nil || p.Purpose != "testing" || p.AddedBy != "u-carol" {
		t.Fatalf("unexpected participation: %+v", p)
	}
	ev := p.PendingEvents()
	if len(ev) != 1 || ev[0].Type != EvJoined || ev[0].AggregateType != AggregateType {
		t.Fatalf("want one department_joined event, got %+v", ev)
	}
}

func TestJoinRules(t *testing.T) {
	cases := map[string]struct {
		mod  func(*JoinInput)
		m    kernel.Meta
		want kernel.Code
	}{
		"no department":      {func(in *JoinInput) { in.DepartmentID = "" }, meta(t0), kernel.CodeValidation},
		"blank purpose":      {func(in *JoinInput) { in.Purpose = "   " }, meta(t0), kernel.CodeValidation},
		"long purpose":       {func(in *JoinInput) { in.Purpose = string(make([]byte, 501)) }, meta(t0), kernel.CodeValidation},
		"primary department": {func(in *JoinInput) { in.DepartmentID = "dept-a1" }, meta(t0), kernel.CodeValidation},
		"start in the past": {func(in *JoinInput) {
			past := t0.Add(-time.Hour)
			in.ValidFrom = past
		}, meta(t0), kernel.CodeValidation},
		"until not after from": {func(in *JoinInput) {
			until := t0
			in.ValidUntil = &until
		}, meta(t0), kernel.CodeValidation},
		"cross org without approval": {func(in *JoinInput) {
			in.OrganizationID = "org-b"
		}, meta(t0), kernel.CodeApprovalRequired},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := base()
			c.mod(&in)
			_, err := Join(in, c.m)
			wantCode(t, err, c.want)
		})
	}
}

func TestCrossOrgWithApprovalIsAllowed(t *testing.T) {
	in := base()
	in.OrganizationID = "org-b"
	if !in.CrossOrg() {
		t.Fatal("org-b department must be cross-organization")
	}
	m := meta(t0)
	m.ApprovalRef = kernel.NewID().String()
	p, err := Join(in, m)
	if err != nil || p.ApprovalRef != m.ApprovalRef {
		t.Fatalf("approved cross-org join: %v %+v", err, p)
	}
}

func TestLeaveKeepsHistoryAndNeedsReason(t *testing.T) {
	p, _ := Join(base(), meta(t0))
	p.ClearEvents()

	noReason := meta(t0.Add(time.Hour))
	noReason.Reason = ""
	wantCode(t, p.Leave(noReason), kernel.CodeValidation)
	if p.ValidUntil != nil {
		t.Fatal("a rejected leave must not change the participation")
	}

	m := meta(t0.Add(time.Hour))
	m.Reason = "phase finished"
	if err := p.Leave(m); err != nil {
		t.Fatal(err)
	}
	if p.ValidUntil == nil || !p.ValidUntil.Equal(t0.Add(time.Hour)) || p.EndReason != "phase finished" || p.EndedBy != "u-carol" || p.Version != 2 {
		t.Fatalf("leave not recorded: %+v", p)
	}
	ev := p.PendingEvents()
	if len(ev) != 1 || ev[0].Type != EvLeft {
		t.Fatalf("want one department_left event, got %+v", ev)
	}
	before := ev[0].Payload.(map[string]any)["before"].(map[string]any)
	if until, _ := before["valid_until"].(*time.Time); until != nil {
		t.Fatalf("the before snapshot must not show the new end: %v", before)
	}
	wantCode(t, p.Leave(m), kernel.CodeInvalidTransition)
}

func TestLeaveBeforeStartIsRefused(t *testing.T) {
	in := base()
	in.ValidFrom = t0.Add(24 * time.Hour)
	p, err := Join(in, meta(t0))
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, p.Leave(meta(t0.Add(time.Hour))), kernel.CodeInvalidTransition)
	wantCode(t, p.Leave(meta(p.ValidFrom)), kernel.CodeInvalidTransition) // zero-length periods violate the table check
}
