import Link from "next/link";
import { CostAllocationForm } from "@/components/cost-allocation-form";
import { ErrorState } from "@/components/error-state";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { Loaded } from "@/lib/api/load";
import type { Approval, CostAllocation, Department } from "@/lib/api/types";
import { ALLOCATION_TOTAL_BP, allocationTotalBp } from "@/lib/domain/cost-allocation";
import { approvalKindLabel, summarizeFinancePayload } from "@/lib/domain/finance-approvals";
import { formatBasisPoints } from "@/lib/domain/money";
import { formatDate, formatDateTime, orDash } from "@/lib/format";

export interface CostAllocationSectionProps {
  projectRef: string;
  /** UTC day (YYYY-MM-DD) for the point-in-time view, or empty for the plan in effect now. */
  asOf: string;
  lines: Loaded<CostAllocation[]>;
  /** Pending finance approvals of both kinds; this section shows finance.cost_allocation. */
  pending: Loaded<Approval[]>;
  /** Active departments of the owner organization, for the request form. */
  departments: Department[];
  orgName: (id: string) => string;
  deptName: (id: string) => string;
  canRequest: boolean;
  blockedReason: string | null;
}

export function CostAllocationSection(props: CostAllocationSectionProps) {
  const { projectRef, asOf, lines, pending, departments, orgName, deptName, canRequest, blockedReason } = props;
  const items = lines.ok ? lines.data : [];
  const pendingChanges = pending.ok ? pending.data.filter((a) => a.kind === "finance.cost_allocation") : [];
  const total = allocationTotalBp(items.map((l) => ({ basisPoints: l.basis_points })));

  return (
    <Card>
      <CardHeader>
        <CardTitle>Cost allocation</CardTitle>
        <CardDescription>
          How the project cost is split. A new plan replaces the whole previous plan from the moment an approver approves it.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        <form method="get" role="search" className="flex flex-wrap items-end gap-4">
          <div className="grid gap-2">
            <Label htmlFor={`${projectRef}-as-of`}>As of (UTC day)</Label>
            <Input id={`${projectRef}-as-of`} name="at" type="date" defaultValue={asOf} className="w-auto" />
          </div>
          <Button type="submit" variant="outline">Apply</Button>
          {asOf ? (
            <Link className="pb-2 text-sm underline underline-offset-4" href={`/projects/${encodeURIComponent(projectRef)}`}>
              Show the current plan
            </Link>
          ) : null}
        </form>

        {!lines.ok ? (
          <ErrorState error={lines.error} />
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {asOf ? "No cost allocation plan was in effect at this time." : "No cost allocation plan is in effect."}
          </p>
        ) : (
          <>
            <p className="text-sm text-muted-foreground">
              {asOf ? `Plan in effect at the end of ${asOf} (UTC).` : "Plan in effect now."} The API returns only the plan in effect at a given time, so earlier plans are reached by choosing their date.
            </p>
            <div className="overflow-x-auto rounded-md border">
              <table className="w-full min-w-[52rem] text-sm">
                <caption className="sr-only">Cost allocation lines</caption>
                <thead className="bg-muted/50 text-left">
                  <tr>
                    <th scope="col" className="px-3 py-2 font-medium">Cost center</th>
                    <th scope="col" className="px-3 py-2 font-medium">Organization</th>
                    <th scope="col" className="px-3 py-2 font-medium">Department</th>
                    <th scope="col" className="px-3 py-2 text-right font-medium">Share</th>
                    <th scope="col" className="px-3 py-2 font-medium">Valid from</th>
                    <th scope="col" className="px-3 py-2 font-medium">Valid until</th>
                    <th scope="col" className="px-3 py-2 font-medium">Approval</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {items.map((l, i) => (
                    <tr key={`${l.plan_id}-${i}`} className="align-top">
                      <td className="px-3 py-2">{l.cost_center}</td>
                      <td className="px-3 py-2">{orgName(l.organization_id)}</td>
                      <td className="px-3 py-2">{deptName(l.department_id)}</td>
                      <td className="px-3 py-2 text-right font-mono tabular-nums">{formatBasisPoints(l.basis_points)}</td>
                      <td className="px-3 py-2 text-xs">{formatDateTime(l.valid_from)}</td>
                      <td className="px-3 py-2 text-xs">{l.valid_until ? formatDateTime(l.valid_until) : "Open"}</td>
                      <td className="px-3 py-2 text-xs">
                        <Link className="underline underline-offset-4" href={`/approvals?status=#approval-${l.approval_ref}`}>
                          View approval
                        </Link>
                      </td>
                    </tr>
                  ))}
                </tbody>
                <tfoot className="border-t font-medium">
                  <tr>
                    <th scope="row" colSpan={3} className="px-3 py-2 text-left">Total</th>
                    <td className="px-3 py-2 text-right font-mono tabular-nums">
                      {formatBasisPoints(total)}
                      {total === ALLOCATION_TOTAL_BP ? null : <span className="sr-only"> (does not total 100%)</span>}
                    </td>
                    <td colSpan={3} />
                  </tr>
                </tfoot>
              </table>
            </div>
            <p className="text-xs text-muted-foreground">
              Valid from {formatDate(items[0]?.valid_from)} for this plan. Shares are shown with two decimals.
            </p>
          </>
        )}

        <section aria-labelledby={`${projectRef}-pending-alloc`} className="grid gap-3">
          <h3 id={`${projectRef}-pending-alloc`} className="font-medium">Pending cost allocation change</h3>
          {!pending.ok ? (
            <ErrorState error={pending.error} />
          ) : pendingChanges.length === 0 ? (
            <p className="text-sm text-muted-foreground">No cost allocation change is waiting for a decision.</p>
          ) : (
            <ul className="grid gap-3">
              {pendingChanges.map((a) => (
                <li key={a.id} className="grid gap-1 rounded-md border p-3 text-sm">
                  <span className="font-medium">{approvalKindLabel(a.kind)}: waiting for approval</span>
                  {(summarizeFinancePayload(a.kind, a.payload) ?? []).map((line, i) => (
                    <span key={`${a.id}-${i}`}>{line}</span>
                  ))}
                  <span className="text-xs text-muted-foreground">
                    Requested {formatDateTime(a.requested_at)} by {a.requested_by}. Reason: {orDash(a.reason)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>

        {canRequest ? (
          <section aria-labelledby={`${projectRef}-request-alloc`} className="grid gap-3">
            <h3 id={`${projectRef}-request-alloc`} className="font-medium">Request allocation change</h3>
            <CostAllocationForm
              projectRef={projectRef}
              departments={departments}
              blockedReason={blockedReason ?? (pendingChanges.length > 0 ? "A cost allocation change is already pending." : null)}
            />
          </section>
        ) : (
          <p className="text-sm text-muted-foreground">Your role on this project does not include cost allocation requests.</p>
        )}
      </CardContent>
    </Card>
  );
}
