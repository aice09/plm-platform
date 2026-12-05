import type { Metadata } from "next";
import Link from "next/link";
import { ErrorState } from "@/components/error-state";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { listApprovalPolicies } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { describePolicySteps, policySource } from "@/lib/domain/approval-policy";

export const metadata: Metadata = { title: "Approval policies" };

export default async function ApprovalPoliciesPage() {
  const policies = await load(listApprovalPolicies);
  return (
    <Card>
      <CardHeader>
        <CardTitle>Approval policies</CardTitle>
        <CardDescription>
          The steps each kind of approval goes through. A change applies to approvals opened after it; open approvals keep their steps.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {!policies.ok ? (
          <ErrorState error={policies.error} />
        ) : (
          <Table>
            <TableCaption>Approval policy for each approval kind</TableCaption>
            <TableHeader>
              <TableRow>
                <TableHead scope="col">Kind</TableHead>
                <TableHead scope="col">Steps</TableHead>
                <TableHead scope="col">Source</TableHead>
                <TableHead scope="col"><span className="sr-only">Actions</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {policies.data.map((p) => (
                <TableRow key={p.kind}>
                  <TableCell className="font-mono text-xs">{p.kind}</TableCell>
                  <TableCell>{describePolicySteps(p.steps)}</TableCell>
                  <TableCell>{policySource(p)}</TableCell>
                  <TableCell className="text-right">
                    <Button asChild variant="outline" size="sm">
                      <Link href={`/admin/approval-policies/${encodeURIComponent(p.kind)}`}>
                        Edit<span className="sr-only"> {p.kind}</span>
                      </Link>
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}
