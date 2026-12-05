import type { Metadata } from "next";
import { ClearOwnerButton, OrganizationOwnerDialog } from "@/components/organization-owner-dialog";
import { ErrorState } from "@/components/error-state";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getDirectoryUser, getOrganizationOwner, listOrganizations } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";

export const metadata: Metadata = { title: "Organizations and owners" };

// The owner of each organization comes from GET /v1/admin/organizations/{id}/owner. A 404 means
// no owner; any other failure is shown as an error for that row, never as "no owner". The owner's
// name comes from GET /v1/directory/users/{id}; when that lookup fails or is 404, the ID is shown.
export default async function OrganizationsPage() {
  const orgs = await load(listOrganizations);
  if (!orgs.ok) return <ErrorState error={orgs.error} />;
  const rows = await Promise.all(
    orgs.data.map(async (org) => {
      const owner = await load(() => getOrganizationOwner(org.id));
      const ownerId = owner.ok && owner.data ? owner.data.user_id : null;
      const user = ownerId ? await load(() => getDirectoryUser(ownerId)) : null;
      const ownerName = user?.ok && user.data ? user.data.display_name : null;
      return { org, owner, ownerName };
    }),
  );

  return (
    <Card>
      <CardHeader>
        <CardTitle>Organizations and owners</CardTitle>
        <CardDescription>
          The owner is recorded per organization. Setting or clearing an owner needs a reason and is audited. Owners are shown by directory ID.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {orgs.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">No organizations in the directory.</p>
        ) : (
          <Table>
            <TableCaption>Organizations and their recorded owners</TableCaption>
            <TableHeader>
              <TableRow>
                <TableHead scope="col">Organization</TableHead>
                <TableHead scope="col">Status</TableHead>
                <TableHead scope="col">Owner</TableHead>
                <TableHead scope="col"><span className="sr-only">Actions</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map(({ org, owner, ownerName }) => {
                return (
                  <TableRow key={org.id}>
                    <TableCell>
                      <div className="font-medium">{org.name}</div>
                      <div className="font-mono text-xs text-muted-foreground break-all">{org.id}</div>
                    </TableCell>
                    <TableCell>
                      <Badge variant={org.active ? "secondary" : "outline"}>{org.active ? "Active" : "Inactive"}</Badge>
                    </TableCell>
                    <TableCell className="text-xs">
                      {!owner.ok ? (
                        <span className="text-destructive">Could not read the owner: {owner.error.message}</span>
                      ) : owner.data ? (
                        <>
                          <div className="font-mono break-all">{ownerName ?? owner.data.user_id}</div>
                          <div className="text-muted-foreground">Set {owner.data.set_at.slice(0, 10)}: {owner.data.reason || "no reason"}</div>
                        </>
                      ) : (
                        "No owner recorded"
                      )}
                    </TableCell>
                    <TableCell>
                      {owner.ok ? (
                        <div className="flex flex-wrap justify-end gap-2">
                          <OrganizationOwnerDialog orgId={org.id} orgName={org.name} currentOwnerId={owner.data?.user_id ?? null} />
                          {owner.data ? <ClearOwnerButton orgId={org.id} orgName={org.name} /> : null}
                        </div>
                      ) : null}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}
