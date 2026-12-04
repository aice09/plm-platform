package domain

import (
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

var now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func meta(reason, approval string) kernel.Meta {
	return kernel.Meta{Actor: kernel.Actor{UserID: "u-owner"}, Now: now, Reason: reason, ApprovalRef: approval}
}

var (
	contributor  = Role{Key: "contributor"}
	externalRole = Role{Key: "external_collaborator", ExternalAllowed: true}
)

func TestAddInternalAndRemove(t *testing.T) {
	ms, err := Add(AddInput{ProjectID: kernel.NewID(), UserID: "u1", Relationship: "INTERNAL", UserActive: true, Role: contributor}, meta("", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !ms.EffectiveAt(now) || ms.EffectiveAt(now.Add(-time.Second)) {
		t.Fatal("effective period wrong")
	}
	if err := ms.Remove(meta("", "")); kernel.CodeOf(err) != kernel.CodeValidation {
		t.Fatal("removal needs a reason")
	}
	m2 := meta("left team", "")
	m2.Now = now.Add(time.Hour)
	if err := ms.Remove(m2); err != nil {
		t.Fatal(err)
	}
	if !ms.EffectiveAt(now.Add(30*time.Minute)) || ms.EffectiveAt(now.Add(2*time.Hour)) {
		t.Fatal("historical effectiveness must be preserved after removal")
	}
	if len(ms.PendingEvents()) != 2 {
		t.Fatal("want added + removed events")
	}
}

func TestExternalCollaboratorRules(t *testing.T) {
	until := now.Add(90 * 24 * time.Hour)
	base := AddInput{ProjectID: kernel.NewID(), UserID: "ext1", Relationship: "EXTERNAL", UserActive: true,
		Role: externalRole, ValidUntil: &until, SponsorID: "u-sponsor", Justification: "joint research"}
	if _, err := Add(base, meta("", "")); kernel.CodeOf(err) != kernel.CodeApprovalRequired {
		t.Fatalf("external access needs approval, got %v", err)
	}
	for name, mut := range map[string]func(*AddInput){
		"no sponsor":    func(i *AddInput) { i.SponsorID = "" },
		"self sponsor":  func(i *AddInput) { i.SponsorID = "ext1" },
		"no expiry":     func(i *AddInput) { i.ValidUntil = nil },
		"too long":      func(i *AddInput) { l := now.Add(400 * 24 * time.Hour); i.ValidUntil = &l },
		"internal role": func(i *AddInput) { i.Role = contributor },
		"no reason":     func(i *AddInput) { i.Justification = "" },
		"inactive user": func(i *AddInput) { i.UserActive = false },
	} {
		in := base
		mut(&in)
		if _, err := Add(in, meta("", "APR-1")); kernel.CodeOf(err) != kernel.CodeValidation {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	ms, err := Add(base, meta("", "APR-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.Expire(meta("", "")); err == nil {
		t.Fatal("must not expire before valid_until")
	}
	late := meta("", "")
	late.Now = until
	if err := ms.Expire(late); err != nil || ms.Status != StatusExpired {
		t.Fatalf("expire: %v", err)
	}
}
