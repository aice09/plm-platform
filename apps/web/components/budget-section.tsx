import Link from "next/link";
import { BudgetChangeForm } from "@/components/budget-change-form";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import type { Loaded } from "@/lib/api/load";
import { orEmpty, type Approval, type BudgetView } from "@/lib/api/types";
import { approvalKindLabel, summarizeFinancePayload } from "@/lib/domain/finance-approvals";
import { formatMinor } from "@/lib/domain/money";
import { formatDateTime, orDash } from "@/lib/format";

export interface BudgetSectionProps {
  projectRef: string;
  budget: Loaded<BudgetView>;
  /** Pending finance approvals of both kinds; this section shows finance.budget_change. */
  pending: Loaded<Approval[]>;
  canRequest: boolean;
  /** Why changes are blocked (for example governance frozen), or null. */
  blockedReason: string | null;
}

export function BudgetSection({ projectRef, budget, pending, canRequest, blockedReason }: BudgetSectionProps) {
  const pendingChanges = pending.ok ? pending.data.filter((a) => a.kind === "finance.budget_change") : [];
  return (
    <Card>
      <CardHeader>
        <CardTitle>Budget</CardTitle>
        <CardDescription>
          A financial limit, not an RMS quota. A change applies only after an approver approves it. Earlier versions are never rewritten.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-6">
        {!budget.ok ? (
          <ErrorState error={budget.error} />
        ) : (
          <BudgetBody budget={budget.data} />
        )}

        <section aria-labelledby={`${projectRef}-pending-budget`} className="grid gap-3">
          <h3 id={`${projectRef}-pending-budget`} className="font-medium">Pending budget change</h3>
          {!pending.ok ? (
            <ErrorState error={pending.error} />
          ) : pendingChanges.length === 0 ? (
            <p className="text-sm text-muted-foreground">No budget change is waiting for a decision.</p>
          ) : (
            <ul className="grid gap-3">
              {pendingChanges.map((a) => (
                <li key={a.id} className="grid gap-1 rounded-md border p-3 text-sm">
                  <span className="font-medium">{approvalKindLabel(a.kind)}: waiting for approval</span>
                  {(summarizeFinancePayload(a.kind, a.payload) ?? []).map((line) => (
                    <span key={line}>{line}</span>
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
          <section aria-labelledby={`${projectRef}-request-budget`} className="grid gap-3">
            <h3 id={`${projectRef}-request-budget`} className="font-medium">Request budget change</h3>
            {budget.ok && pendingChanges.length > 0 ? (
              <p className="text-sm text-muted-foreground">A budget change is already waiting for a decision. Wait for it to be decided before requesting another.</p>
            ) : null}
            {budget.ok ? (
              <BudgetChangeForm
                projectRef={projectRef}
                budgetCurrency={budget.data.current?.currency ?? budget.data.currency}
                baseVersion={budget.data.current?.version_no ?? 0}
                currentAmountMinor={budget.data.current?.amount_minor}
                blockedReason={blockedReason ?? (pendingChanges.length > 0 ? "A budget change is already pending." : null)}
              />
            ) : null}
          </section>
        ) : (
          <p className="text-sm text-muted-foreground">Your role on this project does not include budget change requests.</p>
        )}
      </CardContent>
    </Card>
  );
}

function BudgetBody({ budget }: { budget: BudgetView }) {
  const current = budget.current;
  const versions = orEmpty(budget.versions);
  return (
    <>
      <dl className="grid gap-4 sm:grid-cols-3">
        <div className="grid gap-1">
          <dt className="text-xs font-medium text-muted-foreground">Current approved amount</dt>
          <dd className="text-lg font-semibold">
            {current ? formatMinor(current.amount_minor, current.currency) : "No budget set"}
          </dd>
        </div>
        <div className="grid gap-1">
          <dt className="text-xs font-medium text-muted-foreground">Current version</dt>
          <dd className="text-sm">{current ? `${current.version_no} (${current.kind === "ORIGINAL" ? "original" : "revised"})` : "-"}</dd>
        </div>
        <div className="grid gap-1">
          <dt className="text-xs font-medium text-muted-foreground">Effective from</dt>
          <dd className="text-sm">{current ? formatDateTime(current.effective_from) : "-"}</dd>
        </div>
      </dl>

      <section aria-labelledby="budget-versions" className="grid gap-3">
        <h3 id="budget-versions" className="font-medium">Version history</h3>
        {versions.length === 0 ? (
          <p className="text-sm text-muted-foreground">No budget versions yet.</p>
        ) : (
          <div className="overflow-x-auto rounded-md border">
            <table className="w-full min-w-[48rem] text-sm">
              <caption className="sr-only">Budget versions, oldest first</caption>
              <thead className="bg-muted/50 text-left">
                <tr>
                  <th scope="col" className="px-3 py-2 font-medium">Version</th>
                  <th scope="col" className="px-3 py-2 font-medium">Amount</th>
                  <th scope="col" className="px-3 py-2 font-medium">Effective from</th>
                  <th scope="col" className="px-3 py-2 font-medium">Reason</th>
                  <th scope="col" className="px-3 py-2 font-medium">Impact assessment</th>
                  <th scope="col" className="px-3 py-2 font-medium">Approval</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {versions.map((v) => (
                  <tr key={`${v.budget_id}-${v.version_no}`} className="align-top">
                    <td className="px-3 py-2">
                      {v.version_no} <span className="text-xs text-muted-foreground">{v.kind === "ORIGINAL" ? "Original" : "Revised"}</span>
                    </td>
                    <td className="px-3 py-2 font-mono text-xs">{formatMinor(v.amount_minor, v.currency)}</td>
                    <td className="px-3 py-2 text-xs">{formatDateTime(v.effective_from)}</td>
                    <td className="px-3 py-2">{orDash(v.reason)}</td>
                    <td className="max-w-xs whitespace-pre-wrap break-words px-3 py-2">{orDash(v.impact_assessment)}</td>
                    <td className="px-3 py-2 text-xs">
                      <Link className="underline underline-offset-4" href={`/approvals?status=#approval-${v.approval_ref}`}>
                        View approval
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}
