import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { RoleDeleteButton } from "@/components/role-delete-button";
import { RoleEditDialog, RoleForm } from "@/components/role-form";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getRoles } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty } from "@/lib/api/types";

export const metadata: Metadata = { title: "Roles" };

// The role catalog comes from GET /v1/roles (a map keyed by role key). The openapi has no
// separate admin list, so this page uses the same read as the catalogs page.
export default async function RolesPage() {
  const roles = await load(getRoles);

  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Roles</CardTitle>
          <CardDescription>
            Project roles and the permissions each one grants. System roles are seeded and cannot be changed or deleted.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {!roles.ok ? (
            <ErrorState error={roles.error} />
          ) : (
            <Table>
              <TableCaption>Project roles</TableCaption>
              <TableHeader>
                <TableRow>
                  <TableHead scope="col">Name</TableHead>
                  <TableHead scope="col">Key</TableHead>
                  <TableHead scope="col">Permissions</TableHead>
                  <TableHead scope="col">External access</TableHead>
                  <TableHead scope="col">Type</TableHead>
                  <TableHead scope="col"><span className="sr-only">Actions</span></TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {roles.data.map((r) => (
                  <TableRow key={r.key}>
                    <TableCell className="font-medium">{r.name}</TableCell>
                    <TableCell className="font-mono text-xs">{r.key}</TableCell>
                    <TableCell className="whitespace-normal text-xs">{orEmpty(r.permissions).join(", ") || "None"}</TableCell>
                    <TableCell>{r.external_allowed ? "Allowed" : "Internal only"}</TableCell>
                    <TableCell>
                      <Badge variant={r.system ? "secondary" : "outline"}>{r.system ? "System" : "Configurable"}</Badge>
                    </TableCell>
                    <TableCell>
                      {r.system ? null : (
                        <div className="flex flex-wrap justify-end gap-2">
                          <RoleEditDialog role={r} />
                          <RoleDeleteButton roleKey={r.key} roleName={r.name} />
                        </div>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Create a role</CardTitle>
          <CardDescription>A new configurable role. The key cannot be changed later.</CardDescription>
        </CardHeader>
        <CardContent>
          <RoleForm />
        </CardContent>
      </Card>
    </div>
  );
}
