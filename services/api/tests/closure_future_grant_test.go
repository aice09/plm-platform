package tests

import (
	"context"
	"testing"
	"time"
)

// CLS-1 review fix: an external grant whose valid_from is in the future is still a grant that
// becomes effective on the project. The close must be refused until it has ended.
func TestFutureDatedExternalGrantBlocksClose(t *testing.T) {
	e := setup(t)
	id := activeProject(t, e)
	from := e.clock.Now().Add(24 * time.Hour).Format(time.RFC3339)
	until := e.clock.Now().Add(72 * time.Hour).Format(time.RFC3339)
	acc := e.must(e.do(e.token("carol", nil), "POST", membersPath(id), map[string]any{"user_id": "u-ext",
		"role": "external_collaborator", "sponsor_id": "u-bob", "justification": "joint study",
		"valid_from": from, "valid_until": until}), 202)
	e.must(decide(e, acc.body["approval"].(map[string]any)["id"].(string), "approve"), 200)
	startClosure(e, id)

	body := checklist(t, e, e.token("carol", nil), id)
	if it := itemOf(t, body, "access_and_grants"); it["status"] != "fail" {
		t.Fatalf("a future-dated external grant must fail the access item: %v", it)
	}
	if r := requestClose(e, id); r.status != 409 {
		t.Fatalf("close must be refused while a future external grant is still to run, got %d %v", r.status, r.body)
	}

	// once the grant has ended the close goes through
	e.clock.Advance(73 * time.Hour)
	if n, err := e.app.Members.ExpireDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	if !checklist(t, e, e.token("carol", nil), id)["closable"].(bool) {
		t.Fatal("after the grant ends the checklist must pass")
	}
	e.must(requestClose(e, id), 201)
}
