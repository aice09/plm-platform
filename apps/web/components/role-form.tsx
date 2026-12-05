"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { createRoleAction, replaceRoleAction } from "@/app/(app)/admin/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { Permission, Role } from "@/lib/api/types";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

/** authz.Permission values (services/api/internal/authz). Keep in step with the API. */
export const PROJECT_PERMISSIONS: Permission[] = [
  "project.read",
  "project.update",
  "project.lifecycle",
  "members.read",
  "members.manage",
  "departments.manage",
  "history.read",
  "history.export",
  "finance.read",
  "finance.request",
  "resources.read",
  "resources.request",
  "governance.request",
];

/** The API accepts external access only with these two permissions (422 otherwise). */
const EXTERNAL_PERMISSIONS = new Set<string>(["project.read", "resources.read"]);

export interface RoleFormProps {
  /** Omitted when creating a role. */
  initial?: Role;
  onSaved?: () => void;
}

/** Creates a configurable role, or edits one. The API requires a reason for both. */
export function RoleForm({ initial, onSaved }: RoleFormProps) {
  const uid = useId();
  const router = useRouter();
  const [key, setKey] = useState(initial?.key ?? "");
  const [name, setName] = useState(initial?.name ?? "");
  const [permissions, setPermissions] = useState<string[]>(initial?.permissions ?? []);
  const [externalAllowed, setExternalAllowed] = useState(initial?.external_allowed ?? false);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();

  const togglePermission = (p: string) =>
    setPermissions((prev) => (prev.includes(p) ? prev.filter((x) => x !== p) : [...prev, p]));

  const submit = () => {
    if (!initial && !key.trim()) return setError("A role key is required.");
    if (!name.trim()) return setError("A name is required.");
    if (permissions.length === 0) return setError("Choose at least one permission.");
    if (externalAllowed && permissions.some((p) => !EXTERNAL_PERMISSIONS.has(p))) {
      return setError("External access allows only project.read and resources.read.");
    }
    if (!reason.trim()) return setError("A reason is required.");
    setError(null);
    const input = { name: name.trim(), permissions, externalAllowed, reason: reason.trim() };
    startTransition(async () => {
      const result = initial
        ? await replaceRoleAction(initial.key, input)
        : await createRoleAction({ ...input, key: key.trim() });
      if (result.ok) {
        notifySuccess(initial ? "Role saved." : "Role created.");
        onSaved?.();
        router.refresh();
      } else {
        const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
        setError(`${result.error.message}${suffix}`);
        notifyFailure(result.error);
      }
    });
  };

  return (
    <form
      noValidate
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      {initial ? null : (
        <div className="grid gap-2">
          <Label htmlFor={`${uid}-key`}>Key (required)</Label>
          <Input id={`${uid}-key`} value={key} onChange={(e) => setKey(e.target.value)} className="font-mono" aria-required="true" />
        </div>
      )}
      <div className="grid gap-2">
        <Label htmlFor={`${uid}-name`}>Name (required)</Label>
        <Input id={`${uid}-name`} value={name} onChange={(e) => setName(e.target.value)} aria-required="true" />
      </div>
      <fieldset className="grid gap-2">
        <legend className="text-sm font-medium">Permissions (at least one)</legend>
        <div className="grid gap-2 sm:grid-cols-2">
          {PROJECT_PERMISSIONS.map((p) => (
            <label key={p} className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="size-4 rounded border-input accent-primary"
                checked={permissions.includes(p)}
                onChange={() => togglePermission(p)}
              />
              <span className="font-mono text-xs">{p}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          className="size-4 rounded border-input accent-primary"
          checked={externalAllowed}
          onChange={(e) => setExternalAllowed(e.target.checked)}
        />
        Allow external people (only project.read and resources.read)
      </label>
      <div className="grid gap-2">
        <Label htmlFor={`${uid}-reason`}>Reason (required)</Label>
        <Textarea id={`${uid}-reason`} rows={3} value={reason} onChange={(e) => setReason(e.target.value)} aria-required="true" />
      </div>
      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Role not saved</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <div>
        <Button type="submit" disabled={pending}>
          {pending ? "Saving..." : initial ? "Save role" : "Create role"}
        </Button>
      </div>
    </form>
  );
}

/** Opens RoleForm in a dialog to edit one configurable role. */
export function RoleEditDialog({ role }: { role: Role }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          Edit<span className="sr-only"> role {role.name}</span>
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Edit role</DialogTitle>
          <DialogDescription>
            <span className="font-mono">{role.key}</span>. The key cannot change. The change is audited.
          </DialogDescription>
        </DialogHeader>
        <RoleForm initial={role} onSaved={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}
