"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { addMemberAction } from "@/app/(app)/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { UserPicker } from "@/components/user-picker";
import type { DirectoryUser, Role } from "@/lib/api/types";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";

/** Date-only inputs are interpreted as UTC days, so the timestamp sent does not depend on the server's zone. */
function dayStart(d: string): string | undefined {
  return d ? `${d}T00:00:00Z` : undefined;
}
function dayEnd(d: string): string | undefined {
  return d ? `${d}T23:59:59Z` : undefined;
}

export function MemberAddForm({ projectRef, roles }: { projectRef: string; roles: Role[] }) {
  const router = useRouter();
  const id = useId();
  const [person, setPerson] = useState<DirectoryUser | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const external = person !== null && person.relationship !== "INTERNAL";

  const submit = (form: HTMLFormElement) => {
    const d = new FormData(form);
    const s = (k: string) => String(d.get(k) ?? "").trim();
    const userId = s("user_id");
    if (!userId) {
      setError("Choose a person from the directory search first.");
      return;
    }
    setError(null);
    setInfo(null);
    startTransition(async () => {
      const r = await addMemberAction({
        projectRef,
        userId,
        role: s("role"),
        validFrom: dayStart(s("valid_from")),
        validUntil: dayEnd(s("valid_until")),
        sponsorId: s("sponsor_id") || undefined,
        justification: s("justification") || undefined,
        reason: s("reason") || undefined,
      });
      if (!r.ok) {
        setError(`${r.error.message}${r.error.correlationId ? ` (correlation ID ${r.error.correlationId})` : ""}`);
        notifyFailure(r.error);
        return;
      }
      if (r.data.approval) {
        const msg = "Request submitted. External access needs an approval before it takes effect.";
        setInfo(msg);
        notifySuccess("Membership request submitted for approval.");
      } else {
        notifySuccess("Member added.");
        form.reset();
        setPerson(null);
      }
      router.refresh();
    });
  };

  return (
    <form
      noValidate
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(e.currentTarget);
      }}
    >
      <UserPicker name="user_id" label="Person" required onSelect={setPerson} />
      {person ? (
        <p className="text-xs text-muted-foreground">
          Directory relationship: {person.relationship}
          {external ? ". External collaborators need a sponsor, a justification and an end date." : ""}
        </p>
      ) : null}

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="grid gap-2">
          <Label htmlFor={`${id}-role`}>
            Role <span aria-hidden="true">*</span>
            <span className="sr-only">(required)</span>
          </Label>
          <select id={`${id}-role`} name="role" required aria-required="true" className={selectClass} defaultValue="">
            <option value="" disabled>
              Select a role
            </option>
            {roles.map((r) => (
              <option key={r.key} value={r.key}>
                {r.name}
                {r.external_allowed ? "" : " (internal only)"}
              </option>
            ))}
          </select>
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-reason`}>Reason (optional)</Label>
          <Input id={`${id}-reason`} name="reason" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-from`}>Valid from (UTC day, optional)</Label>
          <Input id={`${id}-from`} name="valid_from" type="date" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-until`}>Valid until (UTC day{external ? ", required for external" : ", optional"})</Label>
          <Input id={`${id}-until`} name="valid_until" type="date" required={external} aria-required={external} />
        </div>
      </div>

      {external ? (
        <div className="grid gap-4 rounded-md border border-dashed p-4">
          <p className="text-sm font-medium">External collaborator</p>
          <UserPicker name="sponsor_id" label="Internal sponsor" required hint="The internal person accountable for this access." />
          <div className="grid gap-2">
            <Label htmlFor={`${id}-justification`}>Justification</Label>
            <Textarea id={`${id}-justification`} name="justification" rows={2} />
          </div>
        </div>
      ) : null}

      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Member not added</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {info ? (
        <Alert role="status">
          <AlertTitle>Waiting for approval</AlertTitle>
          <AlertDescription>{info}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" disabled={pending}>
          {pending ? "Saving..." : "Add member"}
        </Button>
      </div>
    </form>
  );
}
