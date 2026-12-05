import type { Metadata } from "next";
import { ApprovalDecision } from "@/components/approval-decision";
import { ErrorState } from "@/components/error-state";
import { GovernancePanel } from "@/components/governance-panel";
import { StatusBadge } from "@/components/status-badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getMe, getProject, listApprovals, listDepartments } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty } from "@/lib/api/types";
import { canFreezeProject } from "@/lib/domain/manage-links";
import { canDecideApprovals } from "@/lib/domain/platform-roles";
import { formatDateTime, orDash, statusLabel } from "@/lib/format";

export const metadata: Metadata = { title: "Governance" };

export default async function GovernancePage({ params }: { params: Promise<{ ref: string }> }) {
  const { ref } = await params;
  const view = await load(() => getProject(ref));
  if (!view.ok) return <ErrorState error={view.error} />;
  const p = view.data;
  const perms = new Set(orEmpty(p.permissions));
  const canFreeze = canFreezeProject(p.allowed_actions);

  const [me, approvals, depts] = await Promise.all([
    load(getMe),
    load(() => listApprovals({ project: ref, limit: 50 })),
    perms.has("governance.request") || perms.has("project.lifecycle")
      ? load(() => listDepartments(p.owner_organization_id))
      : Promise.resolve(null),
  ]);
  const canDecide = me.ok && canDecideApprovals(me.data.platform_roles);

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="grid gap-6 lg:col-span-2">
        <Card>
          <CardHeader>
            <CardTitle>Governed requests</CardTitle>
            <CardDescription>
              Changes to this project that need an approver. Status changes that approvers decide
              appear here until they are executed or rejected.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {!approvals.ok ? (
              <ErrorState error={approvals.error} />
            ) : (approvals.data.items ?? []).length === 0 ? (
              <p className="text-sm text-muted-foreground">No governed requests for this project.</p>
            ) : (
              <ul className="grid gap-4">
                {(approvals.data.items ?? []).map((a) => (
                  <li key={a.id} className="grid gap-2 rounded-md border p-3 text-sm">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-medium">{a.kind}</span>
                      <span className="rounded-full border px-2 py-0.5 text-xs">{statusLabel(a.status)}</span>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      Requested {formatDateTime(a.requested_at)} by {a.requested_by}. Required role: {a.required_role || "-"}.
                    </p>
                    <p>Reason: {orDash(a.reason)}</p>
                    {a.decided_at ? (
                      <p className="text-xs text-muted-foreground">
                        Decided {formatDateTime(a.decided_at)} by {orDash(a.decided_by)}: {orDash(a.decision_reason)}
                      </p>
                    ) : null}
                    {canDecide && a.status === "PENDING" ? <ApprovalDecision approvalId={a.id} version={a.version} label={a.kind} /> : null}
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>

      <Card className="h-fit">
        <CardHeader>
          <CardTitle>Request a change</CardTitle>
          <CardDescription>
            Current status: <StatusBadge status={p.status} />. Requests open an approval; they do not change the project directly.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {perms.has("governance.request") || perms.has("project.lifecycle") || canFreeze ? (
            <GovernancePanel
              projectRef={ref}
              version={p.version}
              classification={p.classification}
              primaryDepartmentId={p.primary_department_id}
              departments={depts?.ok ? depts.data : []}
              governanceFrozen={p.governance_frozen}
              canRequest={perms.has("governance.request")}
              canLifecycle={perms.has("project.lifecycle")}
              canFreeze={canFreeze}
            />
          ) : (
            <p className="text-sm text-muted-foreground">Your role on this project does not include governance requests.</p>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
