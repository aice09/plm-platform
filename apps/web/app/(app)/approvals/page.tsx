import type { Metadata } from "next";
import Link from "next/link";
import { ApprovalDecision } from "@/components/approval-decision";
import { CursorPagination } from "@/components/pagination";
import { ErrorState } from "@/components/error-state";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { getMe, listApprovals } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { approvalKindLabel, summarizeFinancePayload } from "@/lib/domain/finance-approvals";
import { canDecideApprovals } from "@/lib/domain/platform-roles";
import { formatDateTime, orDash, statusLabel } from "@/lib/format";

export const metadata: Metadata = { title: "Approvals" };

const STATUSES = ["PENDING", "APPROVED", "REJECTED", "CANCELLED", "EXECUTED"] as const;

function one(v: string | string[] | undefined): string | undefined {
  return Array.isArray(v) ? v[0] : v;
}

export default async function ApprovalsPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const sp = await searchParams;
  // No status parameter means the pending queue. An empty status value means all statuses.
  const statusParam = one(sp.status);
  const status = statusParam === undefined ? "PENDING" : statusParam;
  const cursor = one(sp.cursor) || undefined;

  const [me, page] = await Promise.all([
    load(getMe),
    load(() => listApprovals({ status: status || undefined, cursor, limit: 25 })),
  ]);
  const canDecide = me.ok && canDecideApprovals(me.data.platform_roles);

  return (
    <div className="grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Approvals</h1>
        <p className="text-sm text-muted-foreground">
          Requests waiting for a decision. The API checks your role and separation-of-duties rules for each decision.
        </p>
      </div>

      <form method="get" role="search" className="flex flex-wrap items-end gap-4">
        <div className="grid gap-2">
          <Label htmlFor="status">Status</Label>
          <select id="status" name="status" defaultValue={status} className="h-9 rounded-md border border-input bg-background px-3 text-sm">
            <option value="">All statuses</option>
            {STATUSES.map((s) => (
              <option key={s} value={s}>{statusLabel(s)}</option>
            ))}
          </select>
        </div>
        <Button type="submit" variant="outline">Apply</Button>
      </form>

      <Card>
        <CardHeader>
          <CardTitle>Queue</CardTitle>
          <CardDescription>{canDecide ? "You can decide pending requests." : "You can view requests. Only approvers and security reviewers can decide them."}</CardDescription>
        </CardHeader>
        <CardContent>
          {!page.ok ? (
            <>
              <ErrorState error={page.error} />
              {cursor ? (
                <p className="mt-3 text-sm">
                  <Link href={`/approvals?status=${encodeURIComponent(status)}`} className="underline">
                    Start again from the first page
                  </Link>
                </p>
              ) : null}
            </>
          ) : (page.data.items ?? []).length === 0 && !page.data.next_cursor ? (
            <p className="text-sm text-muted-foreground">No requests match this filter.</p>
          ) : (
            <>
              <div className="overflow-x-auto rounded-md border">
                <table className="w-full min-w-[52rem] text-sm">
                  <caption className="sr-only">Approval requests</caption>
                  <thead className="bg-muted/50 text-left">
                    <tr>
                      <th scope="col" className="px-3 py-2 font-medium">Kind</th>
                      <th scope="col" className="px-3 py-2 font-medium">Project</th>
                      <th scope="col" className="px-3 py-2 font-medium">Status</th>
                      <th scope="col" className="px-3 py-2 font-medium">Requested</th>
                      <th scope="col" className="px-3 py-2 font-medium">Reason</th>
                      <th scope="col" className="px-3 py-2 font-medium">Decision</th>
                      <th scope="col" className="px-3 py-2 font-medium"><span className="sr-only">Actions</span></th>
                    </tr>
                  </thead>
                  <tbody className="divide-y">
                    {(page.data.items ?? []).map((a) => (
                      <tr key={a.id} id={`approval-${a.id}`} className="align-top">
                        <td className="px-3 py-2">
                          <span className="font-medium">{approvalKindLabel(a.kind)}</span>
                          <div className="font-mono text-xs text-muted-foreground">{a.kind}</div>
                          {(summarizeFinancePayload(a.kind, a.payload) ?? []).map((line, i) => (
                            <div key={i} className="text-xs">{line}</div>
                          ))}
                        </td>
                        <td className="px-3 py-2">
                          <Link className="underline underline-offset-4" href={`/projects/${a.project_id}/governance`}>
                            Open project
                          </Link>
                        </td>
                        <td className="px-3 py-2">{statusLabel(a.status)}</td>
                        <td className="px-3 py-2 text-xs">
                          {formatDateTime(a.requested_at)}
                          <div className="text-muted-foreground">by {a.requested_by}</div>
                        </td>
                        <td className="px-3 py-2">{orDash(a.reason)}</td>
                        <td className="px-3 py-2 text-xs">
                          {a.decided_at ? (
                            <>
                              {formatDateTime(a.decided_at)} by {orDash(a.decided_by)}
                              <div className="text-muted-foreground">{orDash(a.decision_reason)}</div>
                            </>
                          ) : (
                            "-"
                          )}
                        </td>
                        <td className="px-3 py-2">
                          {canDecide && a.status === "PENDING" ? <ApprovalDecision approvalId={a.id} version={a.version} label={approvalKindLabel(a.kind)} /> : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <CursorPagination basePath="/approvals" params={{ status: status || undefined }} nextCursor={page.data.next_cursor} />
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
