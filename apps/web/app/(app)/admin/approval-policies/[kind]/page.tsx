import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ErrorState } from "@/components/error-state";
import { PolicyEditor } from "@/components/policy-editor";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { listApprovalPolicies } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import type { ApprovalKind } from "@/lib/api/types";
import { policySource } from "@/lib/domain/approval-policy";

export const metadata: Metadata = { title: "Edit approval policy" };

export default async function EditApprovalPolicyPage({ params }: { params: Promise<{ kind: string }> }) {
  const { kind } = await params;
  const policies = await load(listApprovalPolicies);
  if (!policies.ok) return <ErrorState error={policies.error} />;
  const policy = policies.data.find((p) => p.kind === kind);
  if (!policy) notFound();

  return (
    <div className="grid gap-6">
      <Link href="/admin/approval-policies" className="text-sm underline underline-offset-4">
        All approval policies
      </Link>
      <Card>
        <CardHeader>
          <CardTitle className="font-mono text-lg">{policy.kind}</CardTitle>
          <CardDescription>
            {policySource(policy)}. Saving replaces the steps for new approvals of this kind; the change is audited.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <PolicyEditor kind={policy.kind as ApprovalKind} initialSteps={policy.steps ?? []} />
        </CardContent>
      </Card>
    </div>
  );
}
