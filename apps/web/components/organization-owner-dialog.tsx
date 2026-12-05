"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { clearOrganizationOwnerAction, setOrganizationOwnerAction } from "@/app/(app)/admin/actions";
import { ActionDialog } from "@/components/action-dialog";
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
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { UserPicker } from "@/components/user-picker";
import type { DirectoryUser } from "@/lib/api/types";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

export interface OrganizationOwnerDialogProps {
  orgId: string;
  orgName: string;
  /** The current owner's user ID, or null when none is recorded. */
  currentOwnerId: string | null;
}

/** Records a directory user as the organization's owner (replaces any current owner). A reason is required. */
export function OrganizationOwnerDialog({ orgId, orgName, currentOwnerId }: OrganizationOwnerDialogProps) {
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<DirectoryUser | null>(null);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const router = useRouter();
  const reasonId = useId();

  const reset = () => {
    setSelected(null);
    setReason("");
    setError(null);
  };

  const submit = () => {
    if (!selected) return setError("Choose a person from the search results.");
    if (!reason.trim()) return setError("A reason is required.");
    setError(null);
    startTransition(async () => {
      const result = await setOrganizationOwnerAction(orgId, selected.id, reason.trim());
      if (result.ok) {
        notifySuccess("Owner recorded.");
        setOpen(false);
        reset();
        router.refresh();
      } else {
        const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
        setError(`${result.error.message}${suffix}`);
        notifyFailure(result.error);
      }
    });
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return;
        setOpen(next);
        if (!next) reset();
      }}
    >
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          {currentOwnerId ? "Change owner" : "Set owner"}
          <span className="sr-only"> for {orgName}</span>
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{currentOwnerId ? "Change organization owner" : "Set organization owner"}</DialogTitle>
          <DialogDescription>
            {orgName}. The owner must be an active member of this organization. The change is audited.
          </DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <UserPicker
            name="user_id"
            label="Owner"
            required
            hint="Search by name or username (at least 3 characters). Members of this organization among the first 20 matches are listed; narrow the search to find someone."
            filter={(u) => u.organization_id === orgId}
            onSelect={setSelected}
          />
          <div className="grid gap-2">
            <Label htmlFor={reasonId}>Reason (required)</Label>
            <Textarea id={reasonId} rows={3} value={reason} onChange={(e) => setReason(e.target.value)} aria-required="true" />
          </div>
          {error ? (
            <Alert variant="destructive" role="alert">
              <AlertTitle>Owner not recorded</AlertTitle>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? "Saving..." : "Save owner"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Clears the recorded owner. The reason travels in the DELETE body (the API requires it for audit). */
export function ClearOwnerButton({ orgId, orgName }: { orgId: string; orgName: string }) {
  return (
    <ActionDialog
      triggerLabel="Clear owner"
      title="Clear organization owner"
      description={`Removes the recorded owner of ${orgName}. The history stays in the audit log.`}
      confirmLabel="Clear owner"
      successMessage="Owner cleared."
      reasonRequired
      variant="destructive"
      onConfirm={(reason) => clearOrganizationOwnerAction(orgId, reason ?? "")}
    />
  );
}
