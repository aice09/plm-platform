import { describe, expect, it } from "vitest";
import type { LineageGraph, LineageLink, LineageNode, LineageRelation } from "@/lib/api/types";
import { buildLineageTree } from "@/lib/domain/lineage";

const node = (id: string, name: string, direction: LineageNode["direction"] = "ancestor"): LineageNode => ({
  id,
  code: `PRJ-${id}`,
  name,
  status: "ACTIVE",
  direction,
  depth: 1,
});

const link = (relation: LineageRelation, ancestor: string, descendant: string): LineageLink => ({
  relation,
  ancestor_id: ancestor,
  descendant_id: descendant,
  approval_id: "a",
  recorded_at: "2026-01-01T00:00:00Z",
});

const ROOT = node("R", "Root project", "root");
const graph = (nodes: LineageNode[] | null, links: LineageLink[] | null): LineageGraph => ({
  project_id: "R",
  depth: 3,
  nodes,
  links,
});

describe("buildLineageTree relation labels", () => {
  // One test per relation and direction, so a reversed label fails.
  const cases: [LineageRelation, string, string][] = [
    ["SPLIT_FROM", "Split into Root project", "Split from Root project"],
    ["MERGED_INTO", "Merged into Root project", "Merged from Root project"],
    ["SPUN_OFF_FROM", "Spun off to Root project", "Spun off from Root project"],
  ];

  for (const [relation, ancestorLabel, descendantLabel] of cases) {
    it(`${relation} from an ancestor reads as the ancestor's side`, () => {
      const tree = buildLineageTree(graph([ROOT, node("A", "Source")], [link(relation, "A", "R")]));
      expect(tree.ancestors.map((n) => [n.name, n.relation])).toEqual([["Source", ancestorLabel]]);
      expect(tree.descendants).toEqual([]);
    });

    it(`${relation} to a descendant reads as the descendant's side`, () => {
      const tree = buildLineageTree(graph([ROOT, node("D", "Child", "descendant")], [link(relation, "R", "D")]));
      expect(tree.descendants.map((n) => [n.name, n.relation])).toEqual([["Child", descendantLabel]]);
      expect(tree.ancestors).toEqual([]);
    });
  }
});

describe("buildLineageTree structure", () => {
  it("returns an empty tree for null nodes and links", () => {
    expect(buildLineageTree(graph(null, null))).toEqual({ root: null, ancestors: [], descendants: [] });
  });

  it("returns no root when no node is marked as root", () => {
    expect(buildLineageTree(graph([node("A", "Source")], [])).root).toBeNull();
  });

  it("nests generations under the root", () => {
    const tree = buildLineageTree(
      graph(
        [ROOT, node("A", "Grandparent"), node("B", "Parent")],
        [link("SPLIT_FROM", "A", "B"), link("SPLIT_FROM", "B", "R")],
      ),
    );
    expect(tree.root?.id).toBe("R");
    const parent = tree.ancestors[0];
    expect(parent?.name).toBe("Parent");
    expect(parent?.children.map((n) => [n.name, n.relation])).toEqual([["Grandparent", "Split into Parent"]]);
  });

  it("gives a merge survivor one child per predecessor", () => {
    const tree = buildLineageTree(
      graph(
        [ROOT, node("P1", "First"), node("P2", "Second")],
        [link("MERGED_INTO", "P1", "R"), link("MERGED_INTO", "P2", "R")],
      ),
    );
    expect(tree.ancestors.map((n) => n.name)).toEqual(["First", "Second"]);
  });

  it("drops links to projects missing from nodes", () => {
    const tree = buildLineageTree(graph([ROOT], [link("SPUN_OFF_FROM", "HIDDEN", "R")]));
    expect(tree.ancestors).toEqual([]);
  });

  it("stops at a cycle instead of looping", () => {
    const tree = buildLineageTree(
      graph([ROOT, node("A", "Loop")], [link("SPLIT_FROM", "A", "R"), link("SPLIT_FROM", "R", "A")]),
    );
    expect(tree.ancestors.map((n) => n.name)).toEqual(["Loop"]);
    expect(tree.ancestors.map((n) => n.children)).toEqual([[]]);
    expect(tree.descendants.map((n) => n.name)).toEqual(["Loop"]);
    expect(tree.descendants.map((n) => n.children)).toEqual([[]]);
  });
});
