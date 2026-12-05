import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { MemberAddForm } from "@/components/member-add-form";
import { MemberRemoveButton } from "@/components/member-remove-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getProject, getRoles, listMembers } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty } from "@/lib/api/types";
import { formatDate, orDash } from "@/lib/format";

export const metadata: Metadata = { title: "Members" };

function one(v: string | string[] | undefined): string | undefined {
  return Array.isArray(v) ? v[0] : v;
}

export default async function MembersPage({
  params,
  searchParams,
}: {
  params: Promise<{ ref: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { ref } = await params;
  const sp = await searchParams;
  const at = one(sp.at) || undefined; // UTC day, YYYY-MM-DD
  const includeEnded = one(sp.include_ended) === "true";
  const atIso = at ? `${at}T23:59:59Z` : undefined;

  const [view, members, roles] = await Promise.all([
    load(() => getProject(ref)),
    load(() => listMembers(ref, { at: atIso, includeEnded })),
    load(getRoles),
  ]);
  if (!view.ok) return <ErrorState error={view.error} />;
  const perms = new Set(orEmpty(view.data.permissions));
  const roleName = new Map<string, string>();
  if (roles.ok) for (const r of roles.data) roleName.set(r.key, r.name);
  const canManage = perms.has("members.manage");
  const canEdit = canManage && view.data.status !== "CLOSED" && view.data.status !== "ARCHIVED";

  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Members</CardTitle>
          <CardDescription>
            {at
              ? `Members as of the end of ${at} (UTC).`
              : "Current members. Use the date to view who was a member on a given day."}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4">
          <form method="get" role="search" className="flex flex-wrap items-end gap-4">
            <div className="grid gap-2">
              <Label htmlFor="at">As of (UTC day)</Label>
              <Input id="at" name="at" type="date" defaultValue={at ?? ""} className="w-auto" />
            </div>
            <label className="flex items-center gap-2 pb-2 text-sm">
              <input type="checkbox" name="include_ended" value="true" defaultChecked={includeEnded}
                className="size-4 rounded border-input accent-primary" />
              Include ended memberships
            </label>
            <Button type="submit" variant="outline">Apply</Button>
          </form>

          {!members.ok ? (
            <ErrorState error={members.error} />
          ) : members.data.length === 0 ? (
            <p className="text-sm text-muted-foreground">No members found for this view.</p>
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <table className="w-full min-w-[48rem] text-sm">
                <caption className="sr-only">Project members</caption>
                <thead className="bg-muted/50 text-left">
                  <tr>
                    <th scope="col" className="px-3 py-2 font-medium">Person</th>
                    <th scope="col" className="px-3 py-2 font-medium">Role</th>
                    <th scope="col" className="px-3 py-2 font-medium">Relationship</th>
                    <th scope="col" className="px-3 py-2 font-medium">Status</th>
                    <th scope="col" className="px-3 py-2 font-medium">Valid</th>
                    <th scope="col" className="px-3 py-2 font-medium">Sponsor / approval</th>
                    <th scope="col" className="px-3 py-2 font-medium"><span className="sr-only">Actions</span></th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {members.data.map((m) => (
                    <tr key={m.id}>
                      <td className="px-3 py-2 break-all font-mono text-xs">{m.user_id}</td>
                      <td className="px-3 py-2">{roleName.get(m.role) ?? m.role}</td>
                      <td className="px-3 py-2">{m.relationship}</td>
                      <td className="px-3 py-2">
                        <Badge variant={m.status === "ACTIVE" ? "default" : "secondary"}>{m.status.toLowerCase()}</Badge>
                        {m.removal_reason ? (
                          <p className="mt-1 text-xs text-muted-foreground">
                            Removed {formatDate(m.removed_at)}: {m.removal_reason}
                          </p>
                        ) : null}
                      </td>
                      <td className="px-3 py-2 tabular-nums">
                        {formatDate(m.valid_from)} to {m.valid_until ? formatDate(m.valid_until) : "open"}
                      </td>
                      <td className="px-3 py-2 text-xs">
                        <div>Sponsor: {orDash(m.sponsor_id)}</div>
                        <div>Approval: {orDash(m.approval_ref)}</div>
                      </td>
                      <td className="px-3 py-2 text-right">
                        {canEdit && m.status === "ACTIVE" && !at ? (
                          <MemberRemoveButton projectRef={ref} membershipId={m.id} version={m.version} personRef={m.user_id} />
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="text-xs text-muted-foreground">Dates are shown in UTC.</p>
        </CardContent>
      </Card>

      {canEdit ? (
        <Card>
          <CardHeader>
            <CardTitle>Add member</CardTitle>
            <CardDescription>
              Internal people are added directly. External collaborators are added through an approval.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {roles.ok ? (
              <MemberAddForm projectRef={ref} roles={roles.data} />
            ) : (
              <ErrorState error={roles.error} />
            )}
          </CardContent>
        </Card>
      ) : null}
    </div>
  );
}
