import { DepartmentDialog, OrganizationDialog, UserDialog } from "@/components/directory-local";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { Department, DirectoryListing, DirectoryUser, Organization } from "@/lib/api/types";

// The directory tables of the Directory page (ORG-5). With editable false (ldap mode, or no source) they are
// read-only. Inactive rows are shown, as the API returns them.

function StatusBadge({ active }: { active: boolean }) {
  return <Badge variant={active ? "secondary" : "outline"}>{active ? "Active" : "Inactive"}</Badge>;
}

function Empty({ what }: { what: string }) {
  return <p className="text-sm text-muted-foreground">No {what} in the directory yet.</p>;
}

/** The three tables with their create buttons (in local mode). */
export function DirectoryAdminTablesSection({
  editable,
  organizations,
  departments,
  users,
}: {
  editable: boolean;
  organizations: DirectoryListing<Organization>;
  departments: DirectoryListing<Department>;
  users: DirectoryListing<DirectoryUser>;
}) {
  const truncated = organizations.truncated || departments.truncated || users.truncated;
  return (
    <div className="grid gap-8">
      <section className="grid gap-3" aria-labelledby="directory-organizations">
        <div className="flex items-center justify-between gap-2">
          <h3 id="directory-organizations" className="font-medium">Organizations</h3>
          {editable ? <OrganizationDialog /> : null}
        </div>
        <OrganizationsTable organizations={organizations.items} editable={editable} />
      </section>
      <section className="grid gap-3" aria-labelledby="directory-departments">
        <div className="flex items-center justify-between gap-2">
          <h3 id="directory-departments" className="font-medium">Departments</h3>
          {editable ? <DepartmentDialog organizations={organizations.items} /> : null}
        </div>
        <DepartmentsTable departments={departments.items} organizations={organizations.items} editable={editable} />
      </section>
      <section className="grid gap-3" aria-labelledby="directory-users">
        <div className="flex items-center justify-between gap-2">
          <h3 id="directory-users" className="font-medium">Users</h3>
          {editable ? <UserDialog departments={departments.items} /> : null}
        </div>
        <UsersTable users={users.items} departments={departments.items} editable={editable} />
      </section>
      {truncated ? (
        <p className="text-sm text-destructive">Only the first 5000 rows of a table are shown; the list is truncated.</p>
      ) : null}
    </div>
  );
}

export function OrganizationsTable({ organizations, editable }: { organizations: Organization[]; editable: boolean }) {
  if (organizations.length === 0) return <Empty what="organizations" />;
  return (
    <Table>
      <TableCaption>Organizations, active and inactive</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Name</TableHead>
          <TableHead scope="col">Status</TableHead>
          {editable ? <TableHead scope="col"><span className="sr-only">Actions</span></TableHead> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {organizations.map((o) => (
          <TableRow key={o.id}>
            <TableCell>
              <div className="font-medium">{o.name}</div>
              <div className="font-mono text-xs text-muted-foreground break-all">{o.id}</div>
            </TableCell>
            <TableCell>
              <StatusBadge active={o.active} />
            </TableCell>
            {editable ? (
              <TableCell className="text-right">
                <OrganizationDialog organization={o} />
              </TableCell>
            ) : null}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

export function DepartmentsTable({
  departments,
  organizations,
  editable,
}: {
  departments: Department[];
  organizations: Organization[];
  editable: boolean;
}) {
  if (departments.length === 0) return <Empty what="departments" />;
  const orgName = new Map(organizations.map((o) => [o.id, o.name]));
  return (
    <Table>
      <TableCaption>Departments, active and inactive</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Department</TableHead>
          <TableHead scope="col">Organization</TableHead>
          <TableHead scope="col">Status</TableHead>
          {editable ? <TableHead scope="col"><span className="sr-only">Actions</span></TableHead> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {departments.map((d) => (
          <TableRow key={d.id}>
            <TableCell>
              <div className="font-medium">{d.name}</div>
              <div className="font-mono text-xs text-muted-foreground break-all">{d.id}</div>
            </TableCell>
            <TableCell>{orgName.get(d.organization_id) ?? d.organization_id}</TableCell>
            <TableCell>
              <StatusBadge active={d.active} />
            </TableCell>
            {editable ? (
              <TableCell className="text-right">
                <DepartmentDialog department={d} organizations={organizations} />
              </TableCell>
            ) : null}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

export function UsersTable({
  users,
  departments,
  editable,
}: {
  users: DirectoryUser[];
  departments: Department[];
  editable: boolean;
}) {
  if (users.length === 0) return <Empty what="users" />;
  const deptName = new Map(departments.map((d) => [d.id, d.name]));
  return (
    <Table>
      <TableCaption>Directory users, active and inactive</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Username</TableHead>
          <TableHead scope="col">Display name</TableHead>
          <TableHead scope="col">Department</TableHead>
          <TableHead scope="col">Relationship</TableHead>
          <TableHead scope="col">Status</TableHead>
          {editable ? <TableHead scope="col"><span className="sr-only">Actions</span></TableHead> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {users.map((u) => (
          <TableRow key={u.id}>
            <TableCell className="font-mono text-xs">{u.username}</TableCell>
            <TableCell>{u.display_name}</TableCell>
            <TableCell>{u.department_id ? (deptName.get(u.department_id) ?? u.department_id) : "-"}</TableCell>
            <TableCell>{u.relationship}</TableCell>
            <TableCell>
              <StatusBadge active={u.active} />
            </TableCell>
            {editable ? (
              <TableCell className="text-right">
                <UserDialog user={u} departments={departments} />
              </TableCell>
            ) : null}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
