package tests

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// queueFixture is a queue where the reader may read open and not hidden. The reader is an external approver, so the
// queue shows only the rows of projects it reads.
type queueFixture struct {
	e            *env
	reader       string
	carol        string
	open, hidden string
}

func newQueueFixture(t *testing.T) queueFixture {
	t.Helper()
	e := setup(t)
	alice, carol := e.token("alice", nil), e.token("carol", nil)
	approver := e.token("approver", []string{"plm-approver"})
	f := queueFixture{e: e, reader: e.token("ext", []string{"plm-approver"}), carol: carol,
		open: newProject(e, alice), hidden: newProject(e, alice)}
	e.dir.Users["u-ext2"] = organization.User{ID: "u-ext2", Username: "ext2", DisplayName: "ext2", Relationship: "EXTERNAL",
		Active: true, OrgID: "org-x"}
	aid := requestExternal(e, carol, f.open, "ext") // the reader becomes a member of open
	e.must(e.do(approver, "POST", "/v1/approvals/"+aid+"/decision", approveBody, "If-Match", e.approvalETag(aid)), 200)
	return f
}

// queue requests an approval on project, one second after the last, so the queue order is the call order.
func (f queueFixture) queue(project string) string {
	f.e.clock.Advance(time.Second)
	return requestExternal(f.e, f.carol, project, "ext2")
}

// assertOpaqueCursor fails when the token carries any of the approval ids, in text or as the raw UUID bytes.
func assertOpaqueCursor(t *testing.T, token string, ids ...string) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("cursor is not base64url: %v", err)
	}
	for _, id := range ids {
		if strings.Contains(token, id) || strings.Contains(token, strings.ReplaceAll(id, "-", "")) {
			t.Fatalf("cursor %q carries approval id %s in text", token, id)
		}
		u, err := kernel.ParseID(id)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, u[:]) {
			t.Fatalf("cursor %q carries approval id %s as raw bytes", token, id)
		}
	}
}

// SEC-33: a cursor issued to a caller carries nothing of the approvals the caller cannot see, even when the scan cap
// stops the page on a hidden row, and nothing of the visible ones either.
func TestQueueCursorRevealsNoApprovalID(t *testing.T) {
	f := newQueueFixture(t)
	var ids []string
	for i := 0; i < 12; i++ { // more hidden rows than one scan reaches: the cursor is a scanned hidden row
		ids = append(ids, f.queue(f.hidden))
	}
	ids = append(ids, f.queue(f.open))

	first := f.e.must(f.e.do(f.reader, "GET", "/v1/approvals?status=PENDING&limit=1", nil), 200)
	cursor, _ := first.body["next_cursor"].(string)
	if cursor == "" {
		t.Fatal("the scan cap must return a cursor past the hidden rows")
	}
	assertOpaqueCursor(t, cursor, ids...)

	// The cursor from a page that returned a visible row carries no id either.
	f.e.clock.Advance(time.Second)
	second := f.e.must(f.e.do(f.reader, "GET", "/v1/approvals?status=PENDING&limit=1&cursor="+cursor, nil), 200)
	if next, _ := second.body["next_cursor"].(string); next != "" {
		assertOpaqueCursor(t, next, ids...)
	}
}

// SEC-33: a cursor that was changed, cut short, given as a bare approval id (the form before this change), or is
// junk is refused with 422, not treated as the first page or as a position.
func TestQueueTamperedCursorIsRefused(t *testing.T) {
	f := newQueueFixture(t)
	bareID := f.queue(f.open)
	f.queue(f.open)
	page := f.e.must(f.e.do(f.reader, "GET", "/v1/approvals?status=PENDING&limit=1", nil), 200)
	valid, _ := page.body["next_cursor"].(string)
	if valid == "" {
		t.Fatal("the first page must carry a cursor")
	}
	flipped := []byte(valid)
	mid := len(flipped) / 2
	if flipped[mid] == 'A' {
		flipped[mid] = 'B'
	} else {
		flipped[mid] = 'A'
	}
	cases := map[string]string{
		"changed":   string(flipped),
		"truncated": valid[:len(valid)-4],
		"bare id":   bareID,
		"junk":      "not!a!cursor",
	}
	for name, c := range cases {
		r := f.e.do(f.reader, "GET", "/v1/approvals?status=PENDING&limit=1&cursor="+c, nil)
		if r.status != 422 || errCode(r) != "validation_failed" {
			t.Fatalf("%s cursor: want 422 validation_failed, got %d %v", name, r.status, r.body)
		}
	}
	// The untouched cursor still works.
	next := f.e.must(f.e.do(f.reader, "GET", "/v1/approvals?status=PENDING&limit=1&cursor="+valid, nil), 200)
	if len(next.body["items"].([]any)) != 1 {
		t.Fatalf("the valid cursor must return the next row, got %v", next.body)
	}
}

// SEC-33: paging with any limit returns every visible row exactly once, in queue order, across hidden runs longer
// than the scan cap.
func TestQueueOpaqueCursorPagesEveryVisibleRowOnce(t *testing.T) {
	for _, limit := range []string{"1", "2", "3"} {
		t.Run("limit "+limit, func(t *testing.T) {
			f := newQueueFixture(t)
			var visible []string
			for i := 0; i < 24; i++ {
				if i%3 == 0 {
					visible = append(visible, f.queue(f.open))
				} else {
					f.queue(f.hidden)
				}
			}
			var got []string
			cursor := ""
			for pages := 0; pages < 200; pages++ {
				path := "/v1/approvals?status=PENDING&limit=" + limit
				if cursor != "" {
					path += "&cursor=" + cursor
				}
				page := f.e.must(f.e.do(f.reader, "GET", path, nil), 200)
				for _, it := range page.body["items"].([]any) {
					got = append(got, it.(map[string]any)["id"].(string))
				}
				cursor, _ = page.body["next_cursor"].(string)
				if cursor == "" {
					break
				}
			}
			if strings.Join(got, ",") != strings.Join(visible, ",") {
				t.Fatalf("visible rows: want %v, got %v", visible, got)
			}
		})
	}
}
