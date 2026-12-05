import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { LineageTreeView } from "@/components/lineage-tree";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { getProjectLineage } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { buildLineageTree } from "@/lib/domain/lineage";

export const metadata: Metadata = { title: "Lineage" };

const DEFAULT_DEPTH = 3;
const MAX_DEPTH = 10; // the API's maximum

// Anything that is not a whole number from 1 to 10 falls back to the default, as the API does.
function parseDepth(raw: string | undefined): number {
  const n = Number(raw);
  return Number.isInteger(n) && n >= 1 && n <= MAX_DEPTH ? n : DEFAULT_DEPTH;
}

const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";

export default async function LineagePage({
  params,
  searchParams,
}: {
  params: Promise<{ ref: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { ref } = await params;
  const sp = await searchParams;
  const raw = Array.isArray(sp.depth) ? sp.depth[0] : sp.depth;
  const depth = parseDepth(raw);
  const graph = await load(() => getProjectLineage(ref, depth));

  return (
    <Card>
      <CardHeader>
        <CardTitle>Lineage</CardTitle>
        <CardDescription>
          Where this project came from and where it went. Only approved split, merge and spin-off changes record
          lineage. Projects you cannot read are left out.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <form method="get" role="search" className="flex flex-wrap items-end gap-4">
          <div className="grid gap-2">
            <Label htmlFor="lineage-depth">Steps in each direction (1 to {MAX_DEPTH})</Label>
            <select id="lineage-depth" name="depth" defaultValue={String(depth)} className={selectClass}>
              {Array.from({ length: MAX_DEPTH }, (_, i) => i + 1).map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </select>
          </div>
          <Button type="submit" variant="outline">
            Apply
          </Button>
        </form>
        {graph.ok ? <LineageTreeView tree={buildLineageTree(graph.data)} /> : <ErrorState error={graph.error} />}
      </CardContent>
    </Card>
  );
}
