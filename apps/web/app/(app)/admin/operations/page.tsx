import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { OperationsSummaryView } from "@/components/operations-summary";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getMe, getOperations } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { canViewOperations } from "@/lib/domain/platform-roles";

export const metadata: Metadata = { title: "Operations" };

// GET /v1/admin/operations: platform administrators and auditors. The API decides; this check only
// keeps the page from other roles.
export default async function OperationsPage() {
  const me = await load(getMe);
  if (!me.ok) return <ErrorState error={me.error} />;
  if (!canViewOperations(me.data.platform_roles)) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Not authorized</CardTitle>
          <CardDescription>Only platform administrators (plm-admin) and auditors (plm-auditor) can open operations.</CardDescription>
        </CardHeader>
      </Card>
    );
  }
  const summary = await load(getOperations);
  if (!summary.ok) return <ErrorState error={summary.error} />;
  return <OperationsSummaryView summary={summary.data} />;
}
