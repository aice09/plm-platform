import type { Metadata } from "next";
import Link from "next/link";
import { ErrorState } from "@/components/error-state";
import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getMe, listApprovals, listProjects } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty, type ProjectStatus } from "@/lib/api/types";
import { canDecideApprovals } from "@/lib/domain/platform-roles";
import { approvalKindLabel } from "@/lib/domain/finance-approvals";
import { formatDateTime, statusLabel } from "@/lib/format";

export const metadata: Metadata = { title: "Dashboard" };

// One list call feeds the project table and the status counts. The API returns projects the
// caller can see; counts cover only the first page, and the card says so.
const SAMPLE = 100;
const RECENT = 10;

export default async function DashboardPage() {
  const me = await load(getMe);
  const roles = me.ok ? orEmpty(me.data.platform_roles) : [];
  const canDecide = canDecideApprovals(roles);
  const [projects, approvals] = await Promise.all([
    load(() => listProjects({ limit: SAMPLE })),
    canDecide ? load(() => listApprovals({ status: "PENDING", limit: SAMPLE })) : Promise.resolve(null),
  ]);

  const items = projects.ok ? orEmpty(projects.data.items) : [];
  const partial = projects.ok && Boolean(projects.data.next_cursor);
  const byStatus = new Map<string, number>();
  for (const p of items) byStatus.set(p.status, (byStatus.get(p.status) ?? 0) + 1);
  const statuses = [...byStatus.entries()].sort((a, b) => b[1] - a[1]);

  return (
    <div className="grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Dashboard</h1>
        <p className="text-sm text-muted-foreground">Your projects, approvals waiting on you and project counts by status.</p>
      </div>

      <div className="grid gap-6 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle>Your projects</CardTitle>
            <CardDescription>Projects you can see because you are a member or responsible for them.</CardDescription>
          </CardHeader>
          <CardContent>
            {!projects.ok ? (
              <ErrorState error={projects.error} />
            ) : items.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No projects yet. <Link className="underline" href="/projects/new">Create the first draft</Link>.
              </p>
            ) : (
              <Table>
                <TableCaption>
                  <Link className="underline underline-offset-4" href="/projects">All projects</Link>
                </TableCaption>
                <TableHeader>
                  <TableRow>
                    <TableHead scope="col">Code</TableHead>
                    <TableHead scope="col">Name</TableHead>
                    <TableHead scope="col">Status</TableHead>
                    <TableHead scope="col">Updated</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {items.slice(0, RECENT).map((p) => (
                    <TableRow key={p.id}>
                      <TableCell className="font-mono text-xs">
                        <Link className="underline underline-offset-4" href={`/projects/${p.id}`}>
                          {p.code}
                        </Link>
                      </TableCell>
                      <TableCell>{p.name}</TableCell>
                      <TableCell>
                        <StatusBadge status={p.status} />
                      </TableCell>
                      <TableCell className="tabular-nums">{formatDateTime(p.updated_at)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>

        <div className="grid content-start gap-6">
          <Card>
            <CardHeader>
              <CardTitle>Projects by status</CardTitle>
              <CardDescription>
                {partial ? `Counted from the first ${SAMPLE} projects you can see.` : "Counted from all projects you can see."}
              </CardDescription>
            </CardHeader>
            <CardContent>
              {!projects.ok ? (
                <ErrorState error={projects.error} />
              ) : statuses.length === 0 ? (
                <p className="text-sm text-muted-foreground">No projects to count.</p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead scope="col">Status</TableHead>
                      <TableHead scope="col" className="text-right">Projects</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {statuses.map(([status, count]) => (
                      <TableRow key={status}>
                        <TableCell>
                          <StatusBadge status={status as ProjectStatus} />
                        </TableCell>
                        <TableCell className="text-right font-semibold tabular-nums">
                          <span className="sr-only">{statusLabel(status)}: </span>
                          {count}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>

          {approvals !== null ? (
            <Card>
              <CardHeader>
                <CardTitle>Pending approvals you can see</CardTitle>
                <CardDescription>The approval queue lists every pending request you may see. The API checks your step role on each decision.</CardDescription>
              </CardHeader>
              <CardContent className="grid gap-3">
                {!approvals.ok ? (
                  <ErrorState error={approvals.error} />
                ) : (
                  <>
                    <p className="text-3xl font-semibold tabular-nums" aria-live="polite">
                      {orEmpty(approvals.data.items).length}
                      {approvals.data.next_cursor ? "+" : ""}
                    </p>
                    <ul className="grid gap-1 text-sm">
                      {orEmpty(approvals.data.items).slice(0, 3).map((a) => (
                        <li key={a.id} className="flex items-center justify-between gap-2">
                          <span>{approvalKindLabel(a.kind)}</span>
                          <Badge variant="secondary">{statusLabel(a.status)}</Badge>
                        </li>
                      ))}
                    </ul>
                    <Link className="text-sm font-medium underline underline-offset-4" href="/approvals">
                      Open the approval queue
                    </Link>
                  </>
                )}
              </CardContent>
            </Card>
          ) : null}
        </div>
      </div>
    </div>
  );
}
