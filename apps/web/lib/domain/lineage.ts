import type { LineageGraph, LineageLink, LineageNode, LineageRelation } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";

export interface LineageTreeNode {
  id: string;
  code: string;
  name: string;
  status: string;
  /** How this project relates to the project it is nested under, e.g. "Split from PRJ-1". */
  relation: string;
  children: LineageTreeNode[];
}

export interface LineageTree {
  root: LineageNode | null;
  /** Projects this one came from, nested by generation. */
  ancestors: LineageTreeNode[];
  /** Projects this one went to, nested by generation. */
  descendants: LineageTreeNode[];
}

// Phrase for the project being listed, seen from the side of the link it sits on.
const AS_ANCESTOR: Record<LineageRelation, string> = {
  SPLIT_FROM: "Split into",
  MERGED_INTO: "Merged into",
  SPUN_OFF_FROM: "Spun off to",
};
const AS_DESCENDANT: Record<LineageRelation, string> = {
  SPLIT_FROM: "Split from",
  MERGED_INTO: "Merged from",
  SPUN_OFF_FROM: "Spun off from",
};

type Walk = {
  /** Links that lead one step from the given project in this direction. */
  edges: (id: string) => LineageLink[];
  /** The project one step further along. */
  next: (link: LineageLink) => string;
  phrase: Record<LineageRelation, string>;
};

function expand(id: string, path: Set<string>, walk: Walk, nodes: Map<string, LineageNode>): LineageTreeNode[] {
  const out: LineageTreeNode[] = [];
  for (const link of walk.edges(id)) {
    const nextId = walk.next(link);
    if (path.has(nextId)) continue; // a cycle ends here instead of looping
    const node = nodes.get(nextId);
    if (!node) continue;
    path.add(nextId);
    out.push({
      id: node.id,
      code: node.code,
      name: node.name,
      status: node.status,
      relation: `${walk.phrase[link.relation]} ${nodes.get(id)?.name ?? ""}`.trim(),
      children: expand(nextId, path, walk, nodes),
    });
    path.delete(nextId);
  }
  return out;
}

/**
 * Nests the API's flat lineage graph into two trees around the root. Links to projects that
 * are not in `nodes` (unreadable, or beyond depth) are dropped. A merge survivor can have
 * several predecessors, so a node may have several children.
 */
export function buildLineageTree(graph: LineageGraph): LineageTree {
  const nodeList = orEmpty(graph.nodes);
  const nodes = new Map(nodeList.map((n) => [n.id, n]));
  const links = orEmpty(graph.links).filter((l) => nodes.has(l.ancestor_id) && nodes.has(l.descendant_id));
  const root = nodeList.find((n) => n.direction === "root") ?? null;
  if (!root) return { root: null, ancestors: [], descendants: [] };

  const up: Walk = {
    edges: (id) => links.filter((l) => l.descendant_id === id),
    next: (l) => l.ancestor_id,
    phrase: AS_ANCESTOR,
  };
  const down: Walk = {
    edges: (id) => links.filter((l) => l.ancestor_id === id),
    next: (l) => l.descendant_id,
    phrase: AS_DESCENDANT,
  };
  return {
    root,
    ancestors: expand(root.id, new Set([root.id]), up, nodes),
    descendants: expand(root.id, new Set([root.id]), down, nodes),
  };
}
