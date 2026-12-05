package application

import (
	"context"
	"slices"
	"strings"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/project/domain"
)

// Lineage (spec section 12): split, merge and spin-off. Each is a governed change: a request opens an
// approval of its kind, and the decision that completes the approval applies it in the same transaction
// (ADR-0007). The request and the execution both run checkLineage, so an impossible change is refused
// early, and the execution re-checks what may have changed while the approval was pending.

// LineageStore reads and appends lineage links (adapter: project/adapters/postgres).
type LineageStore interface {
	// Up returns the links whose descendant is id: the ancestors of id.
	Up(ctx context.Context, id kernel.ID) ([]domain.Link, error)
	// Down returns the links whose ancestor is id: the descendants of id.
	Down(ctx context.Context, id kernel.ID) ([]domain.Link, error)
	Insert(ctx context.Context, links []domain.Link) error
}

// Limits and defaults of a lineage change and of the graph read.
const (
	MaxLineageParties = 20
	DefaultDepth      = 3
	MaxDepth          = 10
)

// partyKey names the payload list of the other projects a lineage change involves: the children of a split
// or spin-off, or the predecessors of a merge. The project named by the request is the anchor.
func partyKey(kind gdomain.Kind) string {
	if kind == gdomain.KindMerge {
		return "predecessor_ids"
	}
	return "child_ids"
}

// idList parses a payload list of project ids. JSON gives []any and a request payload gives []string.
func idList(v any) ([]kernel.ID, error) {
	var raw []string
	switch x := v.(type) {
	case []string:
		raw = x
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, kernel.Errf(kernel.CodeValidation, "project ids must be strings")
			}
			raw = append(raw, s)
		}
	case nil:
	default:
		return nil, kernel.Errf(kernel.CodeValidation, "project ids must be a list")
	}
	out := make([]kernel.ID, 0, len(raw))
	for _, s := range raw {
		id, err := kernel.ParseID(s)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func idStrings(ids []kernel.ID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

// requestLineage opens the approval of a split, merge or spin-off. Only the request is written here.
func (s *Service) requestLineage(ctx context.Context, sub identity.Subject, ref string, kind gdomain.Kind,
	payload map[string]any, reason string) (*gdomain.Approval, error) {
	// The anchor is resolved before the unit of work, without a lock. The rows are then locked in ID order, the global
	// order every path follows (rows sorted, then advisory locks sorted; LIN-9).
	anchorID, err := s.ResolveID(ctx, ref)
	if err != nil {
		return nil, err
	}
	ids, err := idList(payload[partyKey(kind)])
	if err != nil {
		return nil, err
	}
	if err := checkParties(kind, anchorID, ids); err != nil {
		return nil, err
	}
	var out *gdomain.Approval
	err = s.UoW.Do(ctx, func(ctx context.Context) error {
		rows := map[kernel.ID]*domain.Project{}
		for _, id := range lockOrder(append([]kernel.ID{anchorID}, ids...)) {
			p, err := s.Repo.Get(ctx, id) // FOR UPDATE inside the unit of work
			if err != nil {
				return err
			}
			rows[id] = p
		}
		anchor := rows[anchorID]
		if _, err := s.view(ctx, sub, anchor.State()); err != nil {
			return err
		}
		if err := s.Authz.Require(ctx, sub, authz.GovernanceRequest, anchor.State()); err != nil {
			return err
		}
		others := make([]*domain.Project, 0, len(ids))
		for _, id := range ids {
			p := rows[id]
			if _, err := s.view(ctx, sub, p.State()); err != nil {
				return err
			}
			if err := s.Authz.Require(ctx, sub, authz.GovernanceRequest, p.State()); err != nil {
				return err
			}
			others = append(others, p)
		}
		if err := s.checkLineage(ctx, kind, anchor, others, kernel.ID{}); err != nil {
			return err
		}
		// The payload is rebuilt from the validated ids only: nothing else from the request is stored.
		body := map[string]any{
			gdomain.ProjectIDsKey: idStrings(append([]kernel.ID{anchor.ID()}, ids...)),
			partyKey(kind):        idStrings(ids),
		}
		out, err = s.Approvals.Open(ctx, anchor.ID(), kind, body, s.meta(ctx, sub, reason))
		return err
	})
	return out, err
}

// checkParties checks the shape of a request: the counts and that no project is named twice or as itself.
func checkParties(kind gdomain.Kind, anchor kernel.ID, ids []kernel.ID) error {
	switch kind {
	case gdomain.KindSpinOff:
		if len(ids) != 1 {
			return kernel.Errf(kernel.CodeValidation, "a spin-off names exactly one child project")
		}
	default:
		if len(ids) < 2 || len(ids) > MaxLineageParties {
			return kernel.Errf(kernel.CodeValidation, "%s names 2 to %d projects", kind, MaxLineageParties)
		}
	}
	seen := map[kernel.ID]bool{anchor: true}
	for _, id := range ids {
		if seen[id] {
			return kernel.Errf(kernel.CodeValidation, "a project appears twice, or is the project the change is requested on")
		}
		seen[id] = true
	}
	return nil
}

// checkLineage is the rule set of a lineage change, shared by the request and the execution:
//   - the source (split, spin-off parent) and the survivor and predecessors (merge) must be live, that is
//     ACTIVE, ON_HOLD or SUSPENDED, the states the lifecycle allows to mark as split or merged;
//   - each child of a split or spin-off must be a new project (DRAFT, no lineage yet) created by normal initiation;
//   - a merge must not make a project its own ancestor: a predecessor cannot descend from the survivor (cycle).
func (s *Service) checkLineage(ctx context.Context, kind gdomain.Kind, anchor *domain.Project, others []*domain.Project, exclude kernel.ID) error {
	if err := requireLive(anchor); err != nil {
		return err
	}
	for _, p := range others {
		if kind == gdomain.KindMerge {
			if err := requireLive(p); err != nil {
				return err
			}
			cyc, err := s.isAncestor(ctx, anchor.ID(), p.ID())
			if err != nil {
				return err
			}
			if cyc {
				return kernel.Errf(kernel.CodeConflict, "%s cannot merge into %s: it is already an ancestor of it", p.State().Code, anchor.State().Code)
			}
			continue
		}
		// split and spin-off: the other project is a new child
		if p.Status() != domain.Draft {
			return kernel.Errf(kernel.CodeInvalidTransition, "child %s must be a new project in DRAFT (it is %s)", p.State().Code, p.Status())
		}
		up, err := s.LineageRepo.Up(ctx, p.ID())
		if err != nil {
			return err
		}
		down, err := s.LineageRepo.Down(ctx, p.ID())
		if err != nil {
			return err
		}
		if len(up)+len(down) > 0 {
			return kernel.Errf(kernel.CodeConflict, "child %s already has lineage; only a new project can be a child", p.State().Code)
		}
	}
	// A split or merge ends its source or predecessors, so their closure facts must not block it: external grants
	// not ended, open or allocated resources, and other pending approvals (the CLS-1 checklist facts; LIN-3). A
	// spin-off leaves its parent live and is not checked. exclude is the approval being decided, if any.
	ending := others
	switch kind {
	case gdomain.KindSplit:
		ending = []*domain.Project{anchor}
	case gdomain.KindSpinOff:
		ending = nil
	}
	for _, p := range ending {
		_, blocking, err := s.evaluateClosure(ctx, p, exclude)
		if err != nil {
			return err
		}
		if len(blocking) > 0 {
			return kernel.Errf(kernel.CodeConflict, "project %s has blocking closure facts (%s); a split or merge cannot end it while they stand",
				p.State().Code, strings.Join(blocking, ", "))
		}
	}
	return nil
}

func requireLive(p *domain.Project) error {
	switch p.Status() {
	case domain.Active, domain.OnHold, domain.Suspended:
		return nil
	}
	return kernel.Errf(kernel.CodeInvalidTransition, "project %s is %s; only an ACTIVE, ON_HOLD or SUSPENDED project can take part in a lineage change",
		p.State().Code, p.Status())
}

// isAncestor reports whether target is an ancestor of, or the same as, of. It walks upwards with a visited
// set, so it terminates even if a cycle exists in the stored links.
func (s *Service) isAncestor(ctx context.Context, target, of kernel.ID) (bool, error) {
	seen := map[kernel.ID]bool{of: true}
	queue := []kernel.ID{of}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		links, err := s.LineageRepo.Up(ctx, cur)
		if err != nil {
			return false, err
		}
		for _, l := range links {
			if l.AncestorID == target {
				return true, nil
			}
			if !seen[l.AncestorID] {
				seen[l.AncestorID] = true
				queue = append(queue, l.AncestorID)
			}
		}
	}
	return false, nil
}

// lockOrder returns ids sorted by their text: the one order in which project rows are locked.
func lockOrder(ids []kernel.ID) []kernel.ID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(x, y kernel.ID) int { return strings.Compare(x.String(), y.String()) })
	return out
}

// executeLineage applies an approved split, merge or spin-off in the decision's transaction, and checks the rules
// again first. The rows were locked when the decision was recorded, in ID order (Decide reads every involved project
// inside its transaction), so the reads here do not wait (LIN-9).

func (s *Service) executeLineage(ctx context.Context, a *gdomain.Approval, m kernel.Meta) error {
	ids, err := idList(a.Payload[partyKey(a.Kind)])
	if err != nil {
		return err
	}
	locked := append([]kernel.ID{a.ProjectID}, ids...)
	byID := map[kernel.ID]*domain.Project{}
	for _, id := range locked {
		p, err := s.Repo.Get(ctx, id)
		if err != nil {
			return err
		}
		byID[id] = p
	}
	anchor := byID[a.ProjectID]
	others := make([]*domain.Project, 0, len(ids))
	for _, id := range ids {
		others = append(others, byID[id])
	}
	if err := s.checkLineage(ctx, a.Kind, anchor, others, a.ID); err != nil {
		return err
	}
	if m.Reason == "" {
		m.Reason = a.Reason
	}
	m.ApprovalRef = a.ID.String()

	// The links, and the state changes on the sources: a split ends its source, a merge ends each predecessor.
	// A spin-off leaves its parent live (spec section 12 gives no state for it).
	var links []domain.Link
	before := map[kernel.ID]int64{}
	for _, p := range byID {
		before[p.ID()] = p.Version()
	}
	switch a.Kind {
	case gdomain.KindSplit:
		if err := anchor.MarkLineage(domain.ActMarkSplit, m); err != nil {
			return err
		}
		for _, c := range others {
			links = append(links, domain.Link{Relation: domain.RelSplitFrom, AncestorID: anchor.ID(), DescendantID: c.ID()})
		}
	case gdomain.KindMerge:
		for _, p := range others {
			if err := p.MarkLineage(domain.ActMarkMerged, m); err != nil {
				return err
			}
			links = append(links, domain.Link{Relation: domain.RelMergedInto, AncestorID: p.ID(), DescendantID: anchor.ID()})
		}
	case gdomain.KindSpinOff:
		for _, c := range others {
			links = append(links, domain.Link{Relation: domain.RelSpunOffFrom, AncestorID: anchor.ID(), DescendantID: c.ID()})
		}
	}
	for i := range links {
		links[i].ApprovalID, links[i].RecordedAt = a.ID, m.Now
	}
	if err := s.LineageRepo.Insert(ctx, links); err != nil {
		return err
	}
	// Every involved project journals the change, with the links that touch it (spec section 12: preserve
	// predecessor histories). Save writes the pending events with the project's state.
	for _, id := range locked {
		p := byID[id]
		var touching []domain.Link
		for _, l := range links {
			if l.Involves(id) {
				touching = append(touching, l)
			}
		}
		p.NoteEvent(domain.EvLineageRecorded, map[string]any{"kind": a.Kind, "links": touching}, m)
		if err := s.Repo.Save(ctx, p, before[id]); err != nil {
			return err
		}
	}
	return nil
}

// LineageNode is a project in the lineage graph, as the caller may see it.
type LineageNode struct {
	ID        kernel.ID     `json:"id"`
	Code      string        `json:"code"`
	Name      string        `json:"name"`
	Status    domain.Status `json:"status"`
	Direction string        `json:"direction"` // root, ancestor or descendant
	Depth     int           `json:"depth"`     // steps from the root; 0 for the root
}

// LineageGraph is the lineage of a project: its ancestors and descendants up to Depth steps away.
type LineageGraph struct {
	ProjectID kernel.ID     `json:"project_id"`
	Depth     int           `json:"depth"`
	Nodes     []LineageNode `json:"nodes"`
	Links     []domain.Link `json:"links"`
}

// Lineage returns the graph around a project the caller can read. A project the caller cannot read is left
// out of the graph together with its links, so the graph reveals nothing about it (the same rule as
// approvals, SEC-30). Each direction is walked breadth-first with its own visited set, which stops cycles;
// depth caps the walk.
func (s *Service) Lineage(ctx context.Context, sub identity.Subject, ref string, depth int) (LineageGraph, error) {
	root, err := s.readableProject(ctx, sub, ref)
	if err != nil {
		return LineageGraph{}, err
	}
	if depth == 0 {
		depth = DefaultDepth
	}
	if depth < 1 || depth > MaxDepth {
		return LineageGraph{}, kernel.Errf(kernel.CodeValidation, "depth must be between 1 and %d", MaxDepth)
	}
	rs := root.State()
	g := LineageGraph{ProjectID: rs.ID, Depth: depth, Nodes: []LineageNode{{ID: rs.ID, Code: rs.Code,
		Name: rs.Name, Status: rs.Status, Direction: "root"}}, Links: []domain.Link{}}
	readable := map[kernel.ID]*domain.Project{}
	visible := func(id kernel.ID) (*domain.Project, bool, error) {
		if p, ok := readable[id]; ok {
			return p, p != nil, nil
		}
		p, err := s.Repo.Get(ctx, id)
		if err != nil {
			return nil, false, err
		}
		perms, err := s.Authz.Permissions(ctx, sub, p.State())
		if err != nil {
			return nil, false, err
		}
		if !perms[authz.ProjectRead] {
			readable[id] = nil
			return nil, false, nil
		}
		readable[id] = p
		return p, true, nil
	}
	seenNode := map[kernel.ID]bool{rs.ID: true}
	seenLink := map[domain.Link]bool{}
	walks := []struct {
		direction string
		next      func(context.Context, kernel.ID) ([]domain.Link, error)
		other     func(domain.Link) kernel.ID
	}{
		{"ancestor", s.LineageRepo.Up, func(l domain.Link) kernel.ID { return l.AncestorID }},
		{"descendant", s.LineageRepo.Down, func(l domain.Link) kernel.ID { return l.DescendantID }},
	}
	for _, w := range walks {
		visited := map[kernel.ID]bool{rs.ID: true}
		frontier := []kernel.ID{rs.ID}
		for level := 1; level <= depth && len(frontier) > 0; level++ {
			var nextFrontier []kernel.ID
			for _, cur := range frontier {
				links, err := w.next(ctx, cur)
				if err != nil {
					return LineageGraph{}, err
				}
				for _, l := range links {
					nb := w.other(l)
					p, ok, err := visible(nb)
					if err != nil {
						return LineageGraph{}, err
					}
					if !ok {
						continue
					}
					key := domain.Link{Relation: l.Relation, AncestorID: l.AncestorID, DescendantID: l.DescendantID}
					if !seenLink[key] {
						seenLink[key] = true
						g.Links = append(g.Links, l)
					}
					if visited[nb] {
						continue
					}
					visited[nb] = true
					if !seenNode[nb] {
						seenNode[nb] = true
						st := p.State()
						g.Nodes = append(g.Nodes, LineageNode{ID: nb, Code: st.Code, Name: st.Name, Status: st.Status,
							Direction: w.direction, Depth: level})
					}
					nextFrontier = append(nextFrontier, nb)
				}
			}
			frontier = nextFrontier
		}
	}
	return g, nil
}
