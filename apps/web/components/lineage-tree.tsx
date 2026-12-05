import Link from "next/link";
import { Badge } from "@/components/ui/badge";
import type { LineageTree, LineageTreeNode } from "@/lib/domain/lineage";
import { statusLabel } from "@/lib/format";

/** Read-only lineage view: two nested lists (came from, went to). Relation text is written out. */
export function LineageTreeView({ tree }: { tree: LineageTree }) {
  if (!tree.root || (tree.ancestors.length === 0 && tree.descendants.length === 0)) {
    return (
      <p className="text-sm text-muted-foreground">
        No lineage is recorded for this project. Only approved split, merge and spin-off changes record it.
      </p>
    );
  }
  return (
    <div className="grid gap-6 md:grid-cols-2">
      <section aria-labelledby="lineage-from" className="grid content-start gap-3">
        <h3 id="lineage-from" className="font-medium">Came from</h3>
        {tree.ancestors.length === 0 ? (
          <p className="text-sm text-muted-foreground">No earlier projects are visible to you.</p>
        ) : (
          <LineageNodes nodes={tree.ancestors} />
        )}
      </section>
      <section aria-labelledby="lineage-to" className="grid content-start gap-3">
        <h3 id="lineage-to" className="font-medium">Went to</h3>
        {tree.descendants.length === 0 ? (
          <p className="text-sm text-muted-foreground">No later projects are visible to you.</p>
        ) : (
          <LineageNodes nodes={tree.descendants} />
        )}
      </section>
    </div>
  );
}

function LineageNodes({ nodes }: { nodes: LineageTreeNode[] }) {
  return (
    <ul className="grid gap-2">
      {nodes.map((n) => (
        <li key={n.id} className="grid gap-2">
          <div className="grid gap-1 rounded-md border p-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <Link href={`/projects/${encodeURIComponent(n.id)}`} className="font-medium underline underline-offset-4">
                {n.name}
              </Link>
              <span className="font-mono text-xs text-muted-foreground">{n.code}</span>
              <Badge variant="outline">{statusLabel(n.status)}</Badge>
            </div>
            <p className="text-xs text-muted-foreground">{n.relation}</p>
          </div>
          {n.children.length > 0 ? (
            <div className="ml-4 border-l pl-4">
              <LineageNodes nodes={n.children} />
            </div>
          ) : null}
        </li>
      ))}
    </ul>
  );
}
