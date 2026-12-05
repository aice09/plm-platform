import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getMe, getRoles, listApprovalPolicies } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty, PLATFORM_ROLE_ADMIN } from "@/lib/api/types";
import { describePolicySteps, policySource } from "@/lib/domain/approval-policy";

export const metadata: Metadata = { title: "Catalogs" };

const th = "px-3 py-2 font-medium";

// Read-only. The API enforces plm-admin on the policy list; the check here only avoids a
// request that would be refused and keeps the page explanation clear.
export default async function CatalogsPage() {
  const me = await load(getMe);
  if (!me.ok) return <ErrorState error={me.error} />;
  if (!orEmpty(me.data.platform_roles).includes(PLATFORM_ROLE_ADMIN)) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Catalogs</CardTitle>
          <CardDescription>Only platform administrators can view the approval policies and the role catalog.</CardDescription>
        </CardHeader>
      </Card>
    );
  }

  const [policies, roles] = await Promise.all([load(listApprovalPolicies), load(getRoles)]);

  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Approval policies</CardTitle>
          <CardDescription>
            The steps each kind of approval goes through. Approvals opened after a change use the new steps; open approvals keep
            theirs.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {!policies.ok ? (
            <ErrorState error={policies.error} />
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <table className="w-full min-w-[40rem] text-sm">
                <caption className="sr-only">Approval policy for each approval kind</caption>
                <thead className="bg-muted/50 text-left">
                  <tr>
                    <th scope="col" className={th}>Kind</th>
                    <th scope="col" className={th}>Steps</th>
                    <th scope="col" className={th}>Source</th>
                  </tr>
                </thead>
                <tbody>
                  {policies.data.map((p) => (
                    <tr key={p.kind} className="border-t align-top">
                      <th scope="row" className="px-3 py-2 text-left font-mono text-xs font-normal">{p.kind}</th>
                      <td className="px-3 py-2">{describePolicySteps(p.steps)}</td>
                      <td className="px-3 py-2">{policySource(p)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Role catalog</CardTitle>
          <CardDescription>Project roles and the permissions each one grants. System roles cannot be changed.</CardDescription>
        </CardHeader>
        <CardContent>
          {!roles.ok ? (
            <ErrorState error={roles.error} />
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <table className="w-full min-w-[48rem] text-sm">
                <caption className="sr-only">Project roles</caption>
                <thead className="bg-muted/50 text-left">
                  <tr>
                    <th scope="col" className={th}>Name</th>
                    <th scope="col" className={th}>Key</th>
                    <th scope="col" className={th}>Permissions</th>
                    <th scope="col" className={th}>External access</th>
                    <th scope="col" className={th}>Type</th>
                  </tr>
                </thead>
                <tbody>
                  {roles.data.map((r) => (
                    <tr key={r.key} className="border-t align-top">
                      <td className="px-3 py-2 font-medium">{r.name}</td>
                      <td className="px-3 py-2 font-mono text-xs">{r.key}</td>
                      <td className="px-3 py-2">{orEmpty(r.permissions).join(", ") || "None"}</td>
                      <td className="px-3 py-2">{r.external_allowed ? "Allowed" : "Internal only"}</td>
                      <td className="px-3 py-2">{r.system ? "System" : "Configurable"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
