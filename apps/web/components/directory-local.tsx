"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import {
  createDirectoryDepartmentAction,
  createDirectoryOrganizationAction,
  createDirectoryUserAction,
  replaceDirectoryDepartmentAction,
  replaceDirectoryOrganizationAction,
  replaceDirectoryUserAction,
  type LocalUserInput,
} from "@/app/(app)/admin/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { ActionResult } from "@/lib/api/action";
import type { Department, DirectoryUser, Organization } from "@/lib/api/types";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

// Local directory administration (ORG-5, ADR-0021). The page renders these only in local mode. Each form's state
// lives inside DialogContent, which unmounts when the dialog closes, so every opening starts from the stored row.

const usernamePattern = /^[a-z0-9._-]{1,64}$/;

type Relationship = LocalUserInput["relationship"];

const relationshipLabel: Record<Relationship, string> = {
  INTERNAL: "Internal",
  EXTERNAL: "External",
  RESEARCHER: "Researcher",
};

/** Shared outcome of a save: close and refresh on success, otherwise show the API message with its correlation ID. */
function useSettle(done: () => void, setError: (message: string) => void, saved: string) {
  const router = useRouter();
  return <T,>(result: ActionResult<T>) => {
    if (result.ok) {
      notifySuccess(saved);
      done();
      router.refresh();
      return;
    }
    const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
    setError(`${result.error.message}${suffix}`);
    notifyFailure(result.error);
  };
}

function FormError({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <Alert variant="destructive" role="alert">
      <AlertTitle>Change not saved</AlertTitle>
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  );
}

function Actions({ pending, onCancel, label }: { pending: boolean; onCancel: () => void; label: string }) {
  return (
    <DialogFooter>
      <Button type="button" variant="outline" onClick={onCancel} disabled={pending}>
        Cancel
      </Button>
      <Button type="submit" disabled={pending}>
        {pending ? "Saving..." : label}
      </Button>
    </DialogFooter>
  );
}

// ---- Organizations ----

export function OrganizationDialog({ organization }: { organization?: Organization }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" aria-label={organization ? `Edit ${organization.name}` : "New organization"}>
          {organization ? "Edit" : "New organization"}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{organization ? "Edit organization" : "New organization"}</DialogTitle>
          <DialogDescription>
            Organizations are deactivated, never deleted. An organization with active departments or users cannot be
            deactivated until those are. The change needs a reason and is audited.
          </DialogDescription>
        </DialogHeader>
        <OrganizationForm organization={organization} onDone={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}

function OrganizationForm({ organization, onDone }: { organization?: Organization; onDone: () => void }) {
  const ids = { name: useId(), active: useId(), reason: useId() };
  const [name, setName] = useState(organization?.name ?? "");
  const [active, setActive] = useState(organization?.active ?? true);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const settle = useSettle(onDone, setError, organization ? "Organization saved." : "Organization added.");

  const submit = () => {
    if (!reason.trim()) return setError("A reason is required.");
    if (!name.trim()) return setError("A name is required.");
    setError(null);
    startTransition(async () => {
      settle<Organization>(
        organization
          ? await replaceDirectoryOrganizationAction(organization.id, { name: name.trim(), active, reason: reason.trim() })
          : await createDirectoryOrganizationAction({ name: name.trim(), reason: reason.trim() }),
      );
    });
  };

  return (
    <form noValidate className="grid gap-4" onSubmit={(e) => { e.preventDefault(); submit(); }}>
      <div className="grid gap-2">
        <Label htmlFor={ids.name}>Name</Label>
        <Input id={ids.name} value={name} onChange={(e) => setName(e.target.value)} maxLength={200} />
      </div>
      {organization ? (
        <div className="flex items-center gap-2">
          <input id={ids.active} type="checkbox" className="size-4" checked={active} onChange={(e) => setActive(e.target.checked)} />
          <Label htmlFor={ids.active}>Active</Label>
        </div>
      ) : null}
      <ReasonBox id={ids.reason} value={reason} onChange={setReason} />
      <FormError message={error} />
      <Actions pending={pending} onCancel={onDone} label={organization ? "Save organization" : "Add organization"} />
    </form>
  );
}

// ---- Departments ----

export function DepartmentDialog({ department, organizations }: { department?: Department; organizations: Organization[] }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" aria-label={department ? `Edit ${department.name}` : "New department"}>
          {department ? "Edit" : "New department"}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{department ? "Edit department" : "New department"}</DialogTitle>
          <DialogDescription>
            Moving a department to another organization moves its users with it. A department with active users cannot
            be deactivated until they are moved or deactivated. The change needs a reason and is audited.
          </DialogDescription>
        </DialogHeader>
        <DepartmentForm department={department} organizations={organizations} onDone={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}

function DepartmentForm({
  department,
  organizations,
  onDone,
}: {
  department?: Department;
  organizations: Organization[];
  onDone: () => void;
}) {
  const ids = { org: useId(), name: useId(), active: useId(), reason: useId() };
  // Only active organizations can take a new department; an edit keeps the current one even when inactive.
  const choices = organizations.filter((o) => o.active || o.id === department?.organization_id);
  const [orgId, setOrgId] = useState(department?.organization_id ?? choices[0]?.id ?? "");
  const [name, setName] = useState(department?.name ?? "");
  const [active, setActive] = useState(department?.active ?? true);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const settle = useSettle(onDone, setError, department ? "Department saved." : "Department added.");

  const submit = () => {
    if (!reason.trim()) return setError("A reason is required.");
    if (!name.trim()) return setError("A name is required.");
    if (!orgId) return setError("Choose an organization.");
    setError(null);
    startTransition(async () => {
      settle<Department>(
        department
          ? await replaceDirectoryDepartmentAction(department.id, { organizationId: orgId, name: name.trim(), active, reason: reason.trim() })
          : await createDirectoryDepartmentAction({ organizationId: orgId, name: name.trim(), reason: reason.trim() }),
      );
    });
  };

  return (
    <form noValidate className="grid gap-4" onSubmit={(e) => { e.preventDefault(); submit(); }}>
      <div className="grid gap-2">
        <Label htmlFor={ids.org}>Organization</Label>
        <select
          id={ids.org}
          className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"
          value={orgId}
          onChange={(e) => setOrgId(e.target.value)}
        >
          {choices.map((o) => (
            <option key={o.id} value={o.id}>
              {o.active ? o.name : `${o.name} (inactive)`}
            </option>
          ))}
        </select>
      </div>
      <div className="grid gap-2">
        <Label htmlFor={ids.name}>Name</Label>
        <Input id={ids.name} value={name} onChange={(e) => setName(e.target.value)} maxLength={200} />
      </div>
      {department ? (
        <div className="flex items-center gap-2">
          <input id={ids.active} type="checkbox" className="size-4" checked={active} onChange={(e) => setActive(e.target.checked)} />
          <Label htmlFor={ids.active}>Active</Label>
        </div>
      ) : null}
      <ReasonBox id={ids.reason} value={reason} onChange={setReason} />
      <FormError message={error} />
      <Actions pending={pending} onCancel={onDone} label={department ? "Save department" : "Add department"} />
    </form>
  );
}

// ---- Users ----

export function UserDialog({ user, departments }: { user?: DirectoryUser; departments: Department[] }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" aria-label={user ? `Edit ${user.username}` : "New user"}>
          {user ? "Edit" : "New user"}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{user ? "Edit user" : "New user"}</DialogTitle>
          <DialogDescription>
            The username is fixed and never reused, even after deactivation. The organization follows the department.
            A user also needs a sign-in account with the same username in Keycloak. The change needs a reason and is
            audited.
          </DialogDescription>
        </DialogHeader>
        <UserForm user={user} departments={departments} onDone={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}

function UserForm({ user, departments, onDone }: { user?: DirectoryUser; departments: Department[]; onDone: () => void }) {
  const ids = { username: useId(), name: useId(), dept: useId(), relationship: useId(), active: useId(), reason: useId() };
  // Only active departments take a user; an edit keeps the current one even when inactive.
  const choices = departments.filter((d) => d.active || d.id === user?.department_id);
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState(user?.display_name ?? "");
  const [deptId, setDeptId] = useState(user?.department_id ?? choices[0]?.id ?? "");
  const [relationship, setRelationship] = useState<Relationship>(
    (user?.relationship as Relationship | undefined) ?? "INTERNAL",
  );
  const [active, setActive] = useState(user?.active ?? true);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const settle = useSettle(onDone, setError, user ? "User saved." : "User added.");

  const submit = () => {
    if (!reason.trim()) return setError("A reason is required.");
    if (!user && !usernamePattern.test(username)) {
      return setError("The username uses lowercase letters, digits, dots, dashes and underscores (up to 64).");
    }
    if (!displayName.trim()) return setError("A display name is required.");
    if (!deptId) return setError("Choose a department.");
    setError(null);
    startTransition(async () => {
      settle<DirectoryUser>(
        user
          ? await replaceDirectoryUserAction(user.id, {
              displayName: displayName.trim(),
              departmentId: deptId,
              relationship,
              active,
              reason: reason.trim(),
            })
          : await createDirectoryUserAction({
              username,
              displayName: displayName.trim(),
              departmentId: deptId,
              relationship,
              reason: reason.trim(),
            }),
      );
    });
  };

  return (
    <form noValidate className="grid gap-4" onSubmit={(e) => { e.preventDefault(); submit(); }}>
      <div className="grid gap-2">
        <Label htmlFor={ids.username}>Username</Label>
        {user ? (
          <p id={ids.username} className="font-mono text-sm">{user.username}</p>
        ) : (
          <Input
            id={ids.username}
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            spellCheck={false}
            autoComplete="off"
            maxLength={64}
            aria-describedby={`${ids.username}-hint`}
          />
        )}
        {user ? null : (
          <p id={`${ids.username}-hint`} className="text-xs text-muted-foreground">
            Lowercase letters, digits, dots, dashes and underscores. It cannot be changed later.
          </p>
        )}
      </div>
      <div className="grid gap-2">
        <Label htmlFor={ids.name}>Display name</Label>
        <Input id={ids.name} value={displayName} onChange={(e) => setDisplayName(e.target.value)} maxLength={200} />
      </div>
      <div className="grid gap-2">
        <Label htmlFor={ids.dept}>Department</Label>
        <select
          id={ids.dept}
          className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"
          value={deptId}
          onChange={(e) => setDeptId(e.target.value)}
        >
          {choices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.active ? d.name : `${d.name} (inactive)`}
            </option>
          ))}
        </select>
      </div>
      <div className="grid gap-2">
        <Label htmlFor={ids.relationship}>Relationship</Label>
        <select
          id={ids.relationship}
          className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"
          value={relationship}
          onChange={(e) => setRelationship(e.target.value as Relationship)}
        >
          {(Object.keys(relationshipLabel) as Relationship[]).map((r) => (
            <option key={r} value={r}>
              {relationshipLabel[r]}
            </option>
          ))}
        </select>
      </div>
      {user ? (
        <div className="flex items-center gap-2">
          <input id={ids.active} type="checkbox" className="size-4" checked={active} onChange={(e) => setActive(e.target.checked)} />
          <Label htmlFor={ids.active}>Active</Label>
        </div>
      ) : null}
      <ReasonBox id={ids.reason} value={reason} onChange={setReason} />
      <FormError message={error} />
      <Actions pending={pending} onCancel={onDone} label={user ? "Save user" : "Add user"} />
    </form>
  );
}

function ReasonBox({ id, value, onChange }: { id: string; value: string; onChange: (v: string) => void }) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>Reason (required)</Label>
      <Textarea id={id} rows={2} value={value} onChange={(e) => onChange(e.target.value)} aria-required="true" />
    </div>
  );
}
