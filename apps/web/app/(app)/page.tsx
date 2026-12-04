import type { Metadata } from "next";
import Link from "next/link";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getMe, listApprovals, listProjects } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { PLATFORM_ROLE_APPROVER, type ProjectStatus } from "@/lib/api/types";
import { StatusBadge } from "@/components/status-badge";
import { statusLabel } from "@/lib/format";

export const metadata: Metadata = { title: "Dashboard" };

const SAMPLE = 100;

export default async function DashboardPage() {
  const me = await load(getMe);
  const isApprover = me.ok && (me.data.platform_roles ?? []).includes(PLATFORM_ROLE_APPROVER);
  const [projects, approvals] = await Promise.all([
    load(() => listProjects({ limit: SAMPLE })),
    isApprover ? load(() => listApprovals({ status: "PENDING", limit: SAMPLE })) : Promise.resolve(null),
  ]);

  const byStatus = new Map<string, number>();
  if (projects.ok) for (const p of projects.data.items ?? []) byStatus.set(p.status, (byStatus.get(p.status) ?? 0) + 1);
  const statuses = [...byStatus.entries()].sort((a, b) => b[1] - a[1]);

  return (
    <div className="grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Dashboard</h1>
        <p className="text-sm text-muted-foreground">Projects you can see, grouped by status.</p>
      </div>

      <div className="grid gap-6 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle>Projects by status</CardTitle>
            <CardDescription>
              {projects.ok && projects.data.next_cursor
                ? `Based on the first ${SAMPLE} projects. Open Projects to see all of them.`
                : "All projects visible to you."}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {!projects.ok ? (
              <ErrorState error={projects.error} />
            ) : statuses.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No projects yet. <Link className="underline" href="/projects/new">Create the first draft</Link>.
              </p>
            ) : (
              <ul className="grid gap-2 sm:grid-cols-2">
                {statuses.map(([status, count]) => (
                  <li key={status} className="flex items-center justify-between rounded-md border px-3 py-2">
                    <StatusBadge status={status as ProjectStatus} />
                    <span className="text-lg font-semibold tabular-nums">
                      <span className="sr-only">{statusLabel(status)}: </span>
                      {count}
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <p className="mt-4">
              <Link className="text-sm font-medium underline underline-offset-4" href="/projects">
                Browse all projects
              </Link>
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Pending approvals</CardTitle>
            <CardDescription>
              {isApprover ? "Decisions waiting for you." : "Only approvers see the approval queue."}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {approvals === null ? (
              <p className="text-sm text-muted-foreground">Your role does not include approvals.</p>
            ) : !approvals.ok ? (
              <ErrorState error={approvals.error} />
            ) : (
              <>
                <p className="text-3xl font-semibold tabular-nums" aria-live="polite">
                  {(approvals.data.items ?? []).length}
                  {approvals.data.next_cursor ? "+" : ""}
                </p>
                <p className="mt-2">
                  <Link className="text-sm font-medium underline underline-offset-4" href="/approvals">
                    Open the approval queue
                  </Link>
                </p>
              </>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
