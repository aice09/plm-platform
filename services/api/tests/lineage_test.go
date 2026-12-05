package tests

import (
	"context"
	"sync"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// LIN-1: split, merge and spin-off (spec section 12). Each is a governed change: a change request opens an
// approval of its kind, and the decision that completes it applies the change in the same transaction. The
// lineage is append-only and journaled on every project it involves. The graph read walks ancestors and
// descendants with a depth cap and a visited set.

const evLineageRecorded = "lineage_recorded"

// projectWith initiates a project as tok with the given people, named by username (the directory ids are u-<name>).
// An empty tech lead is left unset.
func projectWith(e *env, tok, sponsor, manager, techLead string) string {
	body := map[string]any{"name": "Lineage", "objective": "map things", "justification": "needed",
		"classification": "INTERNAL", "owner_organization_id": "org-a", "primary_department_id": "dept-a1",
		"sponsor_id": "u-" + sponsor, "manager_id": "u-" + manager}
	if techLead != "" {
		body["technical_lead_id"] = "u-" + techLead
	}
	return e.must(e.do(tok, "POST", "/v1/projects", body), 201).body["id"].(string)
}

// fresh is a new DRAFT project, which is what a split or spin-off child must be.
func fresh(e *env, sponsor, manager string) string {
	return projectWith(e, e.token("alice", nil), sponsor, manager, "")
}

// makeLive takes a DRAFT project through submit, approval and activation, as its manager.
func makeLive(t *testing.T, e *env, id, manager string) {
	t.Helper()
	mgr := e.token(manager, nil)
	e.must(e.write(mgr, "POST", "/v1/projects/"+id+"/submit", nil), 200)
	for _, it := range e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals?status=PENDING", nil), 200).body["items"].([]any) {
		a := it.(map[string]any)
		if a["project_id"] == id {
			e.must(lnDecide(e, a["id"].(string), "approve"), 200)
		}
	}
	e.must(e.write(mgr, "POST", "/v1/projects/"+id+"/activate", nil), 200)
}

// liveProject is an ACTIVE project with the given sponsor and manager.
func liveProject(t *testing.T, e *env, sponsor, manager string) string {
	t.Helper()
	id := projectWith(e, e.token("alice", nil), sponsor, manager, "")
	makeLive(t, e, id, manager)
	return id
}

// lnRequest opens a lineage change request on the anchor project.
func lnRequest(e *env, tok, anchor, kind string, payload map[string]any) resp {
	return e.do(tok, "POST", "/v1/projects/"+anchor+"/change-requests",
		map[string]any{"kind": kind, "payload": payload, "reason": "lineage test"})
}

// lnDecide records the approver's decision on an approval.
func lnDecide(e *env, approvalID, decision string) resp {
	body := map[string]any{"decision": decision, "reason": "decided"}
	if decision == "reject" {
		body["reason"] = "not now"
	}
	return e.do(e.token("approver", []string{"plm-approver"}), "POST", "/v1/approvals/"+approvalID+"/decision", body, "If-Match", e.approvalETag(approvalID))
}

// lnApprove requests a lineage change as carol and approves it, and returns the approval id.
func lnApprove(t *testing.T, e *env, anchor, kind string, payload map[string]any) string {
	t.Helper()
	id := e.must(lnRequest(e, e.token("carol", nil), anchor, kind, payload), 201).body["id"].(string)
	e.must(lnDecide(e, id, "approve"), 200)
	return id
}

func statusOf(t *testing.T, e *env, id string) string {
	t.Helper()
	return e.must(e.do(e.token("carol", nil), "GET", "/v1/projects/"+id, nil), 200).body["status"].(string)
}

func linkCount(t *testing.T, e *env, relation, ancestor, descendant string) int {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM project_lineage l JOIN projects a ON a.id=l.ancestor_id
		JOIN projects d ON d.id=l.descendant_id WHERE l.relation=$1 AND a.id=$2::uuid AND d.id=$3::uuid`,
		relation, ancestor, descendant)
}

func totalLinks(t *testing.T, e *env) int { return count(t, e, `SELECT count(*) FROM project_lineage`) }

func graph(t *testing.T, e *env, tok, id, query string) map[string]any {
	t.Helper()
	return e.must(e.do(tok, "GET", "/v1/projects/"+id+"/lineage"+query, nil), 200).body
}

func nodesOf(g map[string]any) int { return len(g["nodes"].([]any)) }
func linksOf(g map[string]any) int { return len(g["links"].([]any)) }

// Split: the request writes nothing; the approved decision marks the source SPLIT, links each child, and journals
// the change on the source and on every child.
func TestLineageSplitMarksSourceAndLinksChildren(t *testing.T) {
	e := setup(t)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	r := e.must(lnRequest(e, e.token("carol", nil), src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201)

	// Precheck writes: nothing is linked or journaled until the approval is decided.
	if totalLinks(t, e) != 0 || countEvents(t, e, src, evLineageRecorded) != 0 || statusOf(t, e, src) != "ACTIVE" {
		t.Fatal("the request must not change lineage, the source or the journal")
	}
	e.must(lnDecide(e, r.body["id"].(string), "approve"), 200)

	if s := statusOf(t, e, src); s != "SPLIT" {
		t.Fatalf("source after split: %s", s)
	}
	if statusOf(t, e, c1) != "DRAFT" || statusOf(t, e, c2) != "DRAFT" {
		t.Fatal("children stay DRAFT: their own approval path governs them")
	}
	for _, c := range []string{c1, c2} {
		if linkCount(t, e, "SPLIT_FROM", src, c) != 1 {
			t.Fatalf("missing SPLIT_FROM link to %s", c)
		}
		if countEvents(t, e, c, evLineageRecorded) != 1 {
			t.Fatalf("child %s must journal the split once", c)
		}
	}
	if countEvents(t, e, src, evLineageRecorded) != 1 {
		t.Fatal("source must journal the split once")
	}
	g := graph(t, e, e.token("carol", nil), src, "?depth=1")
	if nodesOf(g) != 3 || linksOf(g) != 2 {
		t.Fatalf("graph of the source: %d nodes, %d links", nodesOf(g), linksOf(g))
	}
}

// Merge: each predecessor is marked MERGED and linked to the survivor; the survivor stays live and journals it.
func TestLineageMergeMarksPredecessorsAndKeepsSurvivor(t *testing.T) {
	e := setup(t)
	survivor := liveProject(t, e, "bob", "carol")
	p1, p2 := liveProject(t, e, "bob", "carol"), liveProject(t, e, "bob", "carol")
	lnApprove(t, e, survivor, "project.merge", map[string]any{"predecessor_ids": []string{p1, p2}})

	for _, p := range []string{p1, p2} {
		if statusOf(t, e, p) != "MERGED" {
			t.Fatalf("predecessor %s must be MERGED", p)
		}
		if linkCount(t, e, "MERGED_INTO", p, survivor) != 1 {
			t.Fatalf("missing MERGED_INTO link from %s", p)
		}
		if countEvents(t, e, p, evLineageRecorded) != 1 {
			t.Fatalf("predecessor %s must journal the merge", p)
		}
	}
	if statusOf(t, e, survivor) != "ACTIVE" || countEvents(t, e, survivor, evLineageRecorded) != 1 {
		t.Fatal("the survivor stays ACTIVE and journals the merge once")
	}
}

// Spin-off: the parent stays live (spec section 12 gives it no state), and the new child is linked to it.
func TestLineageSpinOffKeepsParentLive(t *testing.T) {
	e := setup(t)
	parent := liveProject(t, e, "bob", "carol")
	child := fresh(e, "bob", "carol")
	lnApprove(t, e, parent, "project.spin_off", map[string]any{"child_ids": []string{child}})

	if statusOf(t, e, parent) != "ACTIVE" {
		t.Fatalf("parent after spin-off: %s", statusOf(t, e, parent))
	}
	if linkCount(t, e, "SPUN_OFF_FROM", parent, child) != 1 {
		t.Fatal("missing SPUN_OFF_FROM link")
	}
	if countEvents(t, e, parent, evLineageRecorded) != 1 || countEvents(t, e, child, evLineageRecorded) != 1 {
		t.Fatal("parent and child must each journal the spin-off once")
	}
}

// A rejected lineage approval changes nothing.
func TestLineageRejectionChangesNothing(t *testing.T) {
	e := setup(t)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	r := e.must(lnRequest(e, e.token("carol", nil), src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201)
	e.must(lnDecide(e, r.body["id"].(string), "reject"), 200)

	if totalLinks(t, e) != 0 || statusOf(t, e, src) != "ACTIVE" || countEvents(t, e, src, evLineageRecorded) != 0 {
		t.Fatal("a rejected split must leave the source, the links and the journal as they were")
	}
}

// While a lineage approval is pending, the projects it involves take no other governed change, and no second
// lineage change may start on them.
func TestLineagePendingApprovalBlocksInvolvedProjects(t *testing.T) {
	e := setup(t)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	carol := e.token("carol", nil)
	e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201)

	// a second split of the same source
	e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{fresh(e, "bob", "carol"), fresh(e, "bob", "carol")}}), 409)
	// an unrelated governed change on the source
	e.must(lnRequest(e, carol, src, "project.classification", map[string]any{"classification": "INTERNAL"}), 409)

	// a project that a pending spin-off involves cannot be a predecessor of a merge into another survivor, although
	// the survivor itself is not involved in that spin-off
	p := liveProject(t, e, "bob", "carol")
	e.must(lnRequest(e, carol, p, "project.spin_off", map[string]any{"child_ids": []string{fresh(e, "bob", "carol")}}), 201)
	survivor, other := liveProject(t, e, "bob", "carol"), liveProject(t, e, "bob", "carol")
	e.must(lnRequest(e, carol, survivor, "project.merge", map[string]any{"predecessor_ids": []string{p, other}}), 409)
}

// Refusals of a request that the rules do not allow. Each is checked at request time, so no approval opens.
func TestLineageRefusesInvalidParties(t *testing.T) {
	cases := map[string]struct {
		code  string
		setup func(t *testing.T, e *env) (anchor, kind string, payload map[string]any)
	}{
		"child is not a new DRAFT": {"invalid_transition", func(t *testing.T, e *env) (string, string, map[string]any) {
			return liveProject(t, e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{liveProject(t, e, "bob", "carol"), fresh(e, "bob", "carol")}}
		}},
		"child already has lineage": {"conflict", func(t *testing.T, e *env) (string, string, map[string]any) {
			c := fresh(e, "bob", "carol")
			lnApprove(t, e, liveProject(t, e, "bob", "carol"), "project.spin_off", map[string]any{"child_ids": []string{c}})
			return liveProject(t, e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{c, fresh(e, "bob", "carol")}}
		}},
		"split with one child": {"validation_failed", func(t *testing.T, e *env) (string, string, map[string]any) {
			return liveProject(t, e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{fresh(e, "bob", "carol")}}
		}},
		"spin-off with two children": {"validation_failed", func(t *testing.T, e *env) (string, string, map[string]any) {
			return liveProject(t, e, "bob", "carol"), "project.spin_off", map[string]any{"child_ids": []string{fresh(e, "bob", "carol"), fresh(e, "bob", "carol")}}
		}},
		"the project names itself": {"validation_failed", func(t *testing.T, e *env) (string, string, map[string]any) {
			src := liveProject(t, e, "bob", "carol")
			return src, "project.split", map[string]any{"child_ids": []string{src, fresh(e, "bob", "carol")}}
		}},
		"a child named twice": {"validation_failed", func(t *testing.T, e *env) (string, string, map[string]any) {
			c := fresh(e, "bob", "carol")
			return liveProject(t, e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{c, c}}
		}},
		"not a project id": {"validation_failed", func(t *testing.T, e *env) (string, string, map[string]any) {
			return liveProject(t, e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{"nope", fresh(e, "bob", "carol")}}
		}},
		"source is not live": {"invalid_transition", func(t *testing.T, e *env) (string, string, map[string]any) {
			return fresh(e, "bob", "carol"), "project.split", map[string]any{"child_ids": []string{fresh(e, "bob", "carol"), fresh(e, "bob", "carol")}}
		}},
		"merge predecessor is not live": {"invalid_transition", func(t *testing.T, e *env) (string, string, map[string]any) {
			return liveProject(t, e, "bob", "carol"), "project.merge", map[string]any{"predecessor_ids": []string{fresh(e, "bob", "carol"), liveProject(t, e, "bob", "carol")}}
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			anchor, kind, payload := c.setup(t, e)
			before := totalLinks(t, e)
			r := lnRequest(e, e.token("carol", nil), anchor, kind, payload)
			if errCode(r) != c.code {
				t.Fatalf("want %s, got %d %s", c.code, r.status, errCode(r))
			}
			if totalLinks(t, e) != before {
				t.Fatal("a refused request must not link anything")
			}
		})
	}
}

// The approval is decided later, so the execution checks the source again. A source that started closing while the
// split was pending cannot be split: the decision is refused, the approval stays PENDING and nothing is linked.
func TestLineageExecutionRechecksTheSource(t *testing.T) {
	e := setup(t)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	carol := e.token("carol", nil)
	id := e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)
	e.must(e.write(carol, "POST", "/v1/projects/"+src+"/start_closure", map[string]any{"reason": "delivered"}), 200)

	if r := lnDecide(e, id, "approve"); errCode(r) != "invalid_transition" {
		t.Fatalf("a split of a closing source must be refused at execution: %d %s", r.status, errCode(r))
	}
	approval := e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+id, nil), 200)
	if approval.body["status"] != "PENDING" || totalLinks(t, e) != 0 || statusOf(t, e, src) != "CLOSING" {
		t.Fatalf("the refused decision must leave the approval pending and nothing linked: %v", approval.body["status"])
	}
}

// A child cancelled while the split is pending is no longer a new DRAFT project, so the execution refuses the split.
func TestLineageExecutionRechecksTheChildren(t *testing.T) {
	e := setup(t)
	src := liveProject(t, e, "bob", "carol")
	c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
	carol := e.token("carol", nil)
	id := e.must(lnRequest(e, carol, src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)
	e.must(e.write(carol, "POST", "/v1/projects/"+c1+"/cancel", map[string]any{"reason": "dropped"}), 200)

	if r := lnDecide(e, id, "approve"); errCode(r) != "invalid_transition" {
		t.Fatalf("a split naming a cancelled child must be refused at execution: %d %s", r.status, errCode(r))
	}
	approval := e.must(e.do(e.token("approver", []string{"plm-approver"}), "GET", "/v1/approvals/"+id, nil), 200)
	if approval.body["status"] != "PENDING" || totalLinks(t, e) != 0 || statusOf(t, e, src) != "ACTIVE" {
		t.Fatalf("the refused decision must leave the approval pending and nothing linked")
	}
}

// A merge into a project that descends from the predecessor would make a cycle, so it is refused.
func TestLineageMergeThatWouldCreateACycleIsRefused(t *testing.T) {
	e := setup(t)
	parent := liveProject(t, e, "bob", "carol")
	child := fresh(e, "bob", "carol")
	lnApprove(t, e, parent, "project.spin_off", map[string]any{"child_ids": []string{child}})
	makeLive(t, e, child, "carol")

	r := lnRequest(e, e.token("carol", nil), parent, "project.merge", map[string]any{"predecessor_ids": []string{child, fresh(e, "bob", "carol")}})
	if errCode(r) != "conflict" {
		t.Fatalf("merging a descendant into its ancestor must be refused: %d %s", r.status, errCode(r))
	}
}

// Authorization: each party needs governance.request and read access; a decider needs the step's role, must not be
// the requester, and must not have initiated any project the change involves.
func TestLineageAuthzRefusals(t *testing.T) {
	t.Run("a child the requester cannot read is not found", func(t *testing.T) {
		e := setup(t)
		src := liveProject(t, e, "bob", "carol")
		hidden := projectWith(e, e.token("alice", nil), "bob", "dave", "")
		e.must(lnRequest(e, e.token("carol", nil), src, "project.spin_off", map[string]any{"child_ids": []string{hidden}}), 404)
	})
	t.Run("a child the requester can read but cannot change is forbidden", func(t *testing.T) {
		e := setup(t)
		src := liveProject(t, e, "dave", "carol") // dave is sponsor here, so he may request
		// dave is only the technical lead of the child: he reads it but holds no governance.request there
		child := projectWith(e, e.token("alice", nil), "bob", "carol", "dave")
		e.must(lnRequest(e, e.token("dave", nil), src, "project.spin_off", map[string]any{"child_ids": []string{child}}), 403)
	})
	t.Run("the requester cannot decide their own change", func(t *testing.T) {
		e := setup(t)
		src := liveProject(t, e, "bob", "carol")
		c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
		id := e.must(lnRequest(e, e.token("carol", nil), src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)
		e.must(e.do(e.token("carol", []string{"plm-approver"}), "POST", "/v1/approvals/"+id+"/decision",
			map[string]any{"decision": "approve", "reason": "mine"}, "If-Match", e.approvalETag(id)), 403)
	})
	t.Run("a decider who initiated a child is refused", func(t *testing.T) {
		e := setup(t)
		src := liveProject(t, e, "bob", "carol")
		// the approver initiates the child, so the approver is a party to the spin-off
		child := projectWith(e, e.token("approver", []string{"plm-approver"}), "bob", "carol", "")
		id := e.must(lnRequest(e, e.token("carol", nil), src, "project.spin_off", map[string]any{"child_ids": []string{child}}), 201).body["id"].(string)
		e.must(lnDecide(e, id, "approve"), 403)
		if totalLinks(t, e) != 0 {
			t.Fatal("a refused decision must not link anything")
		}
	})
	t.Run("a decider without the step's role is refused", func(t *testing.T) {
		e := setup(t)
		src := liveProject(t, e, "bob", "carol")
		c1, c2 := fresh(e, "bob", "carol"), fresh(e, "bob", "carol")
		id := e.must(lnRequest(e, e.token("carol", nil), src, "project.split", map[string]any{"child_ids": []string{c1, c2}}), 201).body["id"].(string)
		e.must(e.do(e.token("bob", nil), "POST", "/v1/approvals/"+id+"/decision",
			map[string]any{"decision": "approve", "reason": "x"}, "If-Match", e.approvalETag(id)), 403)
	})
}

// Graph: a chain A -> B -> C -> D built by spin-offs. Depth caps the walk, a hidden project is left out with its links,
// and the root must be readable.
func TestLineageGraphDepthAndVisibility(t *testing.T) {
	e := setup(t)
	a := liveProject(t, e, "dave", "carol") // dave is sponsor of A, and can read it
	b := fresh(e, "bob", "carol")
	lnApprove(t, e, a, "project.spin_off", map[string]any{"child_ids": []string{b}})
	makeLive(t, e, b, "carol")
	c := fresh(e, "bob", "carol")
	lnApprove(t, e, b, "project.spin_off", map[string]any{"child_ids": []string{c}})
	makeLive(t, e, c, "carol")
	d := fresh(e, "bob", "carol")
	lnApprove(t, e, c, "project.spin_off", map[string]any{"child_ids": []string{d}})

	carol, dave := e.token("carol", nil), e.token("dave", nil)
	if g := graph(t, e, carol, a, "?depth=1"); nodesOf(g) != 2 || linksOf(g) != 1 {
		t.Fatalf("depth 1: %d nodes %d links", nodesOf(g), linksOf(g))
	}
	if g := graph(t, e, carol, a, "?depth=2"); nodesOf(g) != 3 || linksOf(g) != 2 {
		t.Fatalf("depth 2: %d nodes %d links", nodesOf(g), linksOf(g))
	}
	if g := graph(t, e, carol, a, ""); nodesOf(g) != 4 || linksOf(g) != 3 {
		t.Fatalf("default depth 3: %d nodes %d links", nodesOf(g), linksOf(g))
	}
	// from the far end, the ancestors are reached in the ancestor direction
	g := graph(t, e, carol, d, "")
	dirs := map[string]int{}
	for _, n := range g["nodes"].([]any) {
		dirs[n.(map[string]any)["direction"].(string)]++
	}
	if dirs["root"] != 1 || dirs["ancestor"] != 3 || dirs["descendant"] != 0 {
		t.Fatalf("directions from D: %v", dirs)
	}
	// dave reads A but not B, so the graph stops at A and shows no link to B
	if g := graph(t, e, dave, a, "?depth=5"); nodesOf(g) != 1 || linksOf(g) != 0 {
		t.Fatalf("dave must see only A: %d nodes %d links", nodesOf(g), linksOf(g))
	}
	e.must(e.do(dave, "GET", "/v1/projects/"+b+"/lineage", nil), 404)
	e.must(e.do(carol, "GET", "/v1/projects/"+a+"/lineage?depth=11", nil), 422)
	e.must(e.do(carol, "GET", "/v1/projects/"+a+"/lineage?depth=x", nil), 422)
}

// Cycle protection: a stored cycle (A -> B -> C -> A, inserted below the application) must not loop the walk, and
// every project is expanded at most once in each direction. A counting store observes the expansions.
func TestLineageGraphCycleIsWalkedOnce(t *testing.T) {
	e := setup(t)
	a := liveProject(t, e, "bob", "carol")
	b := fresh(e, "bob", "carol")
	lnApprove(t, e, a, "project.spin_off", map[string]any{"child_ids": []string{b}})
	makeLive(t, e, b, "carol")
	c := fresh(e, "bob", "carol")
	lnApprove(t, e, b, "project.spin_off", map[string]any{"child_ids": []string{c}})
	// close the loop C -> A, bypassing the application rules
	var approval string
	noErr(t, e.db.Pool.QueryRow(context.Background(), `SELECT id::text FROM approvals LIMIT 1`).Scan(&approval))
	execOn(t, e, `INSERT INTO project_lineage (id, relation, ancestor_id, descendant_id, approval_id, recorded_at)
		VALUES ($1, 'SPUN_OFF_FROM', $2::uuid, $3::uuid, $4::uuid, now())`, kernel.NewID(), c, a, approval)

	counting := &countingLineage{inner: e.app.Projects.LineageRepo, up: map[kernel.ID]int{}, down: map[kernel.ID]int{}}
	e.app.Projects.LineageRepo = counting
	g := graph(t, e, e.token("carol", nil), a, "?depth=10")
	if nodesOf(g) != 3 || linksOf(g) != 3 {
		t.Fatalf("cycle A-B-C: want 3 nodes and 3 links, got %d and %d", nodesOf(g), linksOf(g))
	}
	for id, n := range counting.up {
		if n > 1 {
			t.Fatalf("ancestors of %s expanded %d times", id, n)
		}
	}
	for id, n := range counting.down {
		if n > 1 {
			t.Fatalf("descendants of %s expanded %d times", id, n)
		}
	}
}

// Links are facts: the database refuses to update, delete or truncate them (append-only, like the journal).
func TestLineageLinksAreAppendOnly(t *testing.T) {
	e := setup(t)
	a := liveProject(t, e, "bob", "carol")
	c := fresh(e, "bob", "carol")
	lnApprove(t, e, a, "project.spin_off", map[string]any{"child_ids": []string{c}})
	ctx := context.Background()
	if _, err := e.db.Pool.Exec(ctx, `UPDATE project_lineage SET relation='MERGED_INTO'`); err == nil {
		t.Fatal("a lineage link must not be updated")
	}
	if _, err := e.db.Pool.Exec(ctx, `DELETE FROM project_lineage`); err == nil {
		t.Fatal("a lineage link must not be deleted")
	}
	if _, err := e.db.Pool.Exec(ctx, `TRUNCATE project_lineage`); err == nil {
		t.Fatal("project_lineage must not be truncated")
	}
	if linkCount(t, e, "SPUN_OFF_FROM", a, c) != 1 {
		t.Fatal("the link must survive the refused changes")
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func execOn(t *testing.T, e *env, sql string, args ...any) {
	t.Helper()
	if _, err := e.db.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// countingLineage records how often the graph read expands each project in each direction.
type countingLineage struct {
	inner papp.LineageStore
	mu    sync.Mutex
	up    map[kernel.ID]int
	down  map[kernel.ID]int
}

func (c *countingLineage) Up(ctx context.Context, id kernel.ID) ([]pdomain.Link, error) {
	c.mu.Lock()
	c.up[id]++
	c.mu.Unlock()
	return c.inner.Up(ctx, id)
}

func (c *countingLineage) Down(ctx context.Context, id kernel.ID) ([]pdomain.Link, error) {
	c.mu.Lock()
	c.down[id]++
	c.mu.Unlock()
	return c.inner.Down(ctx, id)
}

func (c *countingLineage) Insert(ctx context.Context, links []pdomain.Link) error {
	return c.inner.Insert(ctx, links)
}
