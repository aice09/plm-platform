import type { Metadata } from "next";
import Link from "next/link";
import { CursorPagination } from "@/components/pagination";
import { ErrorState } from "@/components/error-state";
import { StatusBadge } from "@/components/status-badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { listOrganizations, listProjects } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import type { ProjectStatus } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { statusLabel } from "@/lib/format";

export const metadata: Metadata = { title: "Projects" };

const STATUSES: ProjectStatus[] = [
  "DRAFT", "PROPOSED", "UNDER_REVIEW", "APPROVED", "ACTIVE", "ON_HOLD", "SUSPENDED",
  "CLOSING", "CLOSED", "ARCHIVED", "REJECTED", "CANCELLED", "SPLIT", "MERGED",
];
const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";

function one(v: string | string[] | undefined): string | undefined {
  return Array.isArray(v) ? v[0] : v;
}

export default async function ProjectsPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const sp = await searchParams;
  const q = one(sp.q)?.trim() || undefined;
  const status = one(sp.status) || undefined;
  const cursor = one(sp.cursor) || undefined;

  const [page, orgs] = await Promise.all([
    load(() => listProjects({ q, status, cursor, limit: 25 })),
    load(listOrganizations),
  ]);
  const orgName = new Map<string, string>();
  if (orgs.ok) for (const o of orgs.data) orgName.set(o.id, o.name);

  return (
    <div className="grid gap-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Projects</h1>
          <p className="text-sm text-muted-foreground">Search and filter the projects you can see.</p>
        </div>
        <Link href="/projects/new" className={cn(buttonVariants())}>
          New project
        </Link>
      </div>

      <form method="get" role="search" className="grid gap-4 rounded-lg border p-4 sm:grid-cols-[1fr_16rem_auto] sm:items-end">
        <div className="grid gap-2">
          <Label htmlFor="q">Name or code</Label>
          <Input id="q" name="q" type="search" defaultValue={q ?? ""} placeholder="Search projects" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="status">Status</Label>
          <select id="status" name="status" defaultValue={status ?? ""} className={selectClass}>
            <option value="">All statuses</option>
            {STATUSES.map((s) => (
              <option key={s} value={s}>
                {statusLabel(s)}
              </option>
            ))}
          </select>
        </div>
        <Button type="submit">Apply filters</Button>
      </form>

      {!page.ok ? (
        <ErrorState error={page.error} />
      ) : (page.data.items ?? []).length === 0 ? (
        <p className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">
          No projects match these filters.
        </p>
      ) : (
        <>
          <div className="overflow-x-auto rounded-lg border">
            <table className="w-full min-w-[40rem] text-sm">
              <caption className="sr-only">Projects matching the current filters</caption>
              <thead className="bg-muted/50 text-left">
                <tr>
                  <th scope="col" className="px-3 py-2 font-medium">Code</th>
                  <th scope="col" className="px-3 py-2 font-medium">Name</th>
                  <th scope="col" className="px-3 py-2 font-medium">Status</th>
                  <th scope="col" className="px-3 py-2 font-medium">Classification</th>
                  <th scope="col" className="px-3 py-2 font-medium">Owner organization</th>
                  <th scope="col" className="px-3 py-2 font-medium">Updated</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {(page.data.items ?? []).map((p) => (
                  <tr key={p.id} className="hover:bg-accent/40">
                    <td className="px-3 py-2 font-mono text-xs">
                      <Link className="underline underline-offset-4" href={`/projects/${p.id}`}>
                        {p.code}
                      </Link>
                    </td>
                    <td className="px-3 py-2">{p.name}</td>
                    <td className="px-3 py-2"><StatusBadge status={p.status} /></td>
                    <td className="px-3 py-2">{p.classification}</td>
                    <td className="px-3 py-2">{orgName.get(p.owner_organization_id) ?? p.owner_organization_id}</td>
                    <td className="px-3 py-2 tabular-nums">{p.updated_at.slice(0, 10)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <CursorPagination basePath="/projects" params={{ q, status }} nextCursor={page.data.next_cursor} />
        </>
      )}
    </div>
  );
}
