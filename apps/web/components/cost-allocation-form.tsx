"use client";

import Link from "next/link";
import { useId, useRef, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { requestCostAllocationAction, type CostAllocationLineInput } from "@/app/(app)/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { Department } from "@/lib/api/types";
import {
  ALLOCATION_TOTAL_BP,
  allocationTotalBp,
  isAllocationComplete,
  MAX_ALLOCATION_LINES,
} from "@/lib/domain/cost-allocation";
import { formatBasisPoints, MoneyError, parsePercentToBasisPoints } from "@/lib/domain/money";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";
import { newIdempotencyKey, shouldRotateKey } from "@/lib/ui/idempotency";

const COST_CENTER_MAX = 64;
const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50";

interface DraftLine {
  id: number;
  costCenter: string;
  departmentId: string;
  percent: string;
}

export interface CostAllocationFormProps {
  projectRef: string;
  /** Active departments of the owner organization, the only ones offered. */
  departments: Department[];
  /** Why requests are blocked (for example governance frozen or one already pending). Null when allowed. */
  blockedReason: string | null;
}

/** Basis points for one draft line, or the reason it is not valid yet (empty counts as not yet entered). */
function lineShare(percent: string): { bp?: number; error?: string } {
  if (percent.trim() === "") return {};
  try {
    return { bp: parsePercentToBasisPoints(percent) };
  } catch (err) {
    return { error: err instanceof MoneyError ? err.message : "Check this share." };
  }
}

/**
 * Requests a complete replacement cost allocation. The total is computed in integer basis points and
 * must be exactly 10000 before the request can be sent. The API answers 202 with an approval.
 */
export function CostAllocationForm({ projectRef, departments, blockedReason }: CostAllocationFormProps) {
  const blocked = blockedReason !== null;
  const id = useId();
  const router = useRouter();
  const nextId = useRef(2);
  const [lines, setLines] = useState<DraftLine[]>([{ id: 1, costCenter: "", departmentId: "", percent: "" }]);
  const [reason, setReason] = useState("");
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [created, setCreated] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const keyRef = useRef<{ key: string; body: string | null }>({ key: newIdempotencyKey(), body: null });

  const shares = lines.map((l) => lineShare(l.percent));
  const validShares = shares.every((s) => s.bp !== undefined);
  const totalBp = allocationTotalBp(shares.map((s) => ({ basisPoints: s.bp ?? 0 })));
  const complete = validShares && isAllocationComplete(shares.map((s) => ({ basisPoints: s.bp ?? 0 })));
  const lineErrors = lines.map((l, i) => {
    const e: Partial<Record<"costCenter" | "departmentId" | "percent", string>> = {};
    if (!l.costCenter.trim()) e.costCenter = "Enter a cost center.";
    else if (l.costCenter.trim().length > COST_CENTER_MAX) e.costCenter = `Use at most ${COST_CENTER_MAX} characters.`;
    if (!l.departmentId) e.departmentId = "Choose a department.";
    if (shares[i]?.error) e.percent = shares[i]?.error;
    else if (shares[i]?.bp === undefined) e.percent = "Enter a share.";
    return e;
  });
  const reasonError = reason.trim() ? undefined : "Give a reason for the change.";
  const canSubmit = !blocked && !pending && complete && reasonError === undefined && lineErrors.every((e) => Object.keys(e).length === 0);

  const update = (lineId: number, patch: Partial<DraftLine>) =>
    setLines((prev) => prev.map((l) => (l.id === lineId ? { ...l, ...patch } : l)));

  const addLine = () => {
    const newId = nextId.current++;
    setLines((prev) => [...prev, { id: newId, costCenter: "", departmentId: "", percent: "" }]);
  };
  const removeLine = (lineId: number) => setLines((prev) => prev.filter((l) => l.id !== lineId));

  const submit = (ev: React.FormEvent<HTMLFormElement>) => {
    ev.preventDefault();
    if (!canSubmit) return;
    setSubmitError(null);
    const payload: CostAllocationLineInput[] = lines.map((l, i) => ({
      costCenter: l.costCenter.trim(),
      departmentId: l.departmentId,
      basisPoints: shares[i]?.bp ?? 0,
    }));
    const body = JSON.stringify({ payload, reason: reason.trim() });
    if (keyRef.current.body !== body) keyRef.current = { key: newIdempotencyKey(), body };
    const key = keyRef.current.key;

    startTransition(async () => {
      const r = await requestCostAllocationAction(projectRef, payload, reason.trim(), key);
      if (shouldRotateKey(r)) keyRef.current = { key: newIdempotencyKey(), body: null };
      if (!r.ok) {
        const suffix = r.error.correlationId ? ` (correlation ID ${r.error.correlationId})` : "";
        setSubmitError(`${r.error.message}${suffix}`);
        notifyFailure(r.error);
        return;
      }
      setCreated(r.data.id);
      setLines([{ id: nextId.current++, costCenter: "", departmentId: "", percent: "" }]);
      setReason("");
      notifySuccess("Cost allocation change requested.");
      router.refresh();
    });
  };

  const totalText = `${formatBasisPoints(totalBp)} of ${formatBasisPoints(ALLOCATION_TOTAL_BP)}`;

  return (
    <form noValidate className="grid gap-4" onSubmit={submit}>
      {blockedReason ? <p className="text-sm text-muted-foreground">{blockedReason}</p> : null}
      {departments.length === 0 ? (
        <p className="text-sm text-muted-foreground">No active departments are available for the owner organization.</p>
      ) : null}

      <fieldset className="grid gap-4" disabled={blocked || pending || departments.length === 0}>
        <legend className="text-sm font-medium">Allocation lines (up to {MAX_ALLOCATION_LINES})</legend>
        {lines.map((l, i) => {
          const errs = lineErrors[i] ?? {};
          return (
            <div key={l.id} className="grid gap-3 rounded-md border p-3 sm:grid-cols-[1fr_1fr_8rem_auto] sm:items-start">
              <div className="grid gap-2">
                <Label htmlFor={`${id}-cc-${l.id}`}>Cost center {i + 1}</Label>
                <Input
                  id={`${id}-cc-${l.id}`}
                  name="cost_center"
                  maxLength={COST_CENTER_MAX}
                  value={l.costCenter}
                  onChange={(e) => update(l.id, { costCenter: e.target.value })}
                  aria-invalid={errs.costCenter ? true : undefined}
                  aria-describedby={errs.costCenter ? `${id}-cc-${l.id}-err` : undefined}
                />
                {errs.costCenter ? <p id={`${id}-cc-${l.id}-err`} className="text-xs text-destructive">{errs.costCenter}</p> : null}
              </div>
              <div className="grid gap-2">
                <Label htmlFor={`${id}-dept-${l.id}`}>Department {i + 1}</Label>
                <select
                  id={`${id}-dept-${l.id}`}
                  name="department_id"
                  className={selectClass}
                  value={l.departmentId}
                  onChange={(e) => update(l.id, { departmentId: e.target.value })}
                  aria-invalid={errs.departmentId ? true : undefined}
                  aria-describedby={errs.departmentId ? `${id}-dept-${l.id}-err` : undefined}
                >
                  <option value="">Select a department</option>
                  {departments.map((d) => (
                    <option key={d.id} value={d.id}>{d.name}</option>
                  ))}
                </select>
                {errs.departmentId ? <p id={`${id}-dept-${l.id}-err`} className="text-xs text-destructive">{errs.departmentId}</p> : null}
              </div>
              <div className="grid gap-2">
                <Label htmlFor={`${id}-pct-${l.id}`}>Share (%)</Label>
                <Input
                  id={`${id}-pct-${l.id}`}
                  name="percent"
                  inputMode="decimal"
                  autoComplete="off"
                  placeholder="33.33"
                  value={l.percent}
                  onChange={(e) => update(l.id, { percent: e.target.value })}
                  aria-invalid={errs.percent ? true : undefined}
                  aria-describedby={errs.percent ? `${id}-pct-${l.id}-err` : undefined}
                />
                {errs.percent ? <p id={`${id}-pct-${l.id}-err`} className="text-xs text-destructive">{errs.percent}</p> : null}
              </div>
              <div className="sm:pt-6">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => removeLine(l.id)}
                  disabled={lines.length === 1}
                  aria-label={`Remove line ${i + 1}`}
                >
                  Remove
                </Button>
              </div>
            </div>
          );
        })}
        <div>
          <Button type="button" variant="outline" size="sm" onClick={addLine} disabled={lines.length >= MAX_ALLOCATION_LINES}>
            Add line
          </Button>
        </div>
      </fieldset>

      <p
        id={`${id}-total`}
        aria-live="polite"
        className={complete ? "text-sm font-medium" : "text-sm text-destructive"}
      >
        Total: {totalText}.{" "}
        {complete ? "The lines add up to 100.00%." : "The lines must add up to exactly 100.00% before you can submit."}
      </p>

      <div className="grid gap-2">
        <Label htmlFor={`${id}-reason`}>Reason (required)</Label>
        <Textarea
          id={`${id}-reason`}
          name="reason"
          rows={2}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          disabled={blocked || pending}
          aria-invalid={reasonError && reason.length > 0 ? true : undefined}
        />
      </div>

      {submitError ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Cost allocation change not requested</AlertTitle>
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      ) : null}
      {created ? (
        <Alert role="status">
          <AlertTitle>Waiting for approval</AlertTitle>
          <AlertDescription>
            The new allocation applies only after an approver approves it. Approval{" "}
            <span className="font-mono text-xs">{created}</span>.{" "}
            <Link className="underline underline-offset-4" href="/approvals?status=">
              Open approvals
            </Link>
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap items-center justify-end gap-3">
        {!complete || reasonError ? (
          <p id={`${id}-why`} className="text-xs text-muted-foreground">
            {!complete ? "Submit is available when the lines total 100.00%." : reasonError}
          </p>
        ) : null}
        <Button type="submit" disabled={!canSubmit} aria-describedby={`${id}-why`}>
          {pending ? "Submitting..." : "Request allocation change"}
        </Button>
      </div>
    </form>
  );
}
