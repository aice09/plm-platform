"use client";

import { useId, useRef, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { replaceApprovalPolicyAction } from "@/app/(app)/admin/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { ApprovalKind, ApprovalStep } from "@/lib/api/types";
import { DECISION_ROLES } from "@/lib/domain/platform-roles";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

const MAX_STEPS = 5;
const MAX_QUORUM = 10;
const selectClass = "h-9 rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";
const inputClass = "h-9 w-24 rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";

interface DraftStep {
  id: number;
  role: string;
  quorum: string;
}

/** Edits the ordered steps of one approval kind. Sends PUT with a required reason. */
export function PolicyEditor({ kind, initialSteps }: { kind: ApprovalKind; initialSteps: ApprovalStep[] }) {
  const uid = useId();
  const router = useRouter();
  // Step IDs are React keys: keep one counter across renders so an added step never reuses an ID.
  const nextId = useRef(Math.max(initialSteps.length, 1) + 1);
  const [steps, setSteps] = useState<DraftStep[]>(() =>
    (initialSteps.length > 0 ? initialSteps : [{ role: DECISION_ROLES[0], quorum: 1 }]).map((s, i) => ({
      id: i + 1,
      role: s.role,
      quorum: String(s.quorum),
    })),
  );
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();

  const update = (id: number, patch: Partial<DraftStep>) =>
    setSteps((prev) => prev.map((s) => (s.id === id ? { ...s, ...patch } : s)));

  const submit = () => {
    const quorums = steps.map((s) => Number(s.quorum));
    if (steps.length < 1 || steps.length > MAX_STEPS) return setError(`A policy has 1 to ${MAX_STEPS} steps.`);
    if (quorums.some((q) => !Number.isInteger(q) || q < 1 || q > MAX_QUORUM)) {
      return setError(`Each quorum is a whole number from 1 to ${MAX_QUORUM}.`);
    }
    if (!reason.trim()) return setError("A reason is required.");
    setError(null);
    startTransition(async () => {
      const result = await replaceApprovalPolicyAction(
        kind,
        steps.map((s) => ({ role: s.role, quorum: Number(s.quorum) })),
        reason.trim(),
      );
      if (result.ok) {
        notifySuccess("Approval policy saved.");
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
      className="grid gap-6"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <fieldset className="grid gap-4" disabled={pending}>
        <legend className="text-sm font-medium">Steps, in order</legend>
        {steps.map((s, i) => (
          <div key={s.id} className="flex flex-wrap items-end gap-3 rounded-md border p-3">
            <div className="grid gap-2">
              <Label htmlFor={`${uid}-role-${s.id}`}>Step {i + 1} role</Label>
              <select id={`${uid}-role-${s.id}`} value={s.role} className={selectClass} onChange={(e) => update(s.id, { role: e.target.value })}>
                {DECISION_ROLES.map((r) => (
                  <option key={r} value={r}>{r}</option>
                ))}
              </select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor={`${uid}-quorum-${s.id}`}>Quorum</Label>
              <input
                id={`${uid}-quorum-${s.id}`}
                type="number"
                inputMode="numeric"
                min={1}
                max={MAX_QUORUM}
                value={s.quorum}
                onChange={(e) => update(s.id, { quorum: e.target.value })}
                className={inputClass}
              />
            </div>
            <Button type="button" variant="ghost" size="sm" disabled={steps.length === 1} onClick={() => setSteps((prev) => prev.filter((x) => x.id !== s.id))}>
              Remove<span className="sr-only"> step {i + 1}</span>
            </Button>
          </div>
        ))}
        <div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={steps.length >= MAX_STEPS}
            onClick={() => setSteps((prev) => [...prev, { id: nextId.current++, role: DECISION_ROLES[0], quorum: "1" }])}
          >
            Add step
          </Button>
        </div>

        <div className="grid gap-2">
          <Label htmlFor={`${uid}-reason`}>Reason (required)</Label>
          <Textarea id={`${uid}-reason`} rows={3} value={reason} onChange={(e) => setReason(e.target.value)} aria-required="true" />
        </div>
      </fieldset>

      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Policy not saved</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div>
        <Button type="submit" disabled={pending}>
          {pending ? "Saving..." : "Save policy"}
        </Button>
      </div>
    </form>
  );
}
