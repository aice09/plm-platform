"use client";

import Link from "next/link";
import { useId, useRef, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { requestBudgetChangeAction, type BudgetChangeInput } from "@/app/(app)/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { assertEntryCurrency, MoneyError, parseMajorToMinor, toWireMinor } from "@/lib/domain/money";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";
import { newIdempotencyKey, shouldRotateKey } from "@/lib/ui/idempotency";

const IMPACT_MAX = 2000;
const CURRENCY = /^[A-Z]{3}$/;

export interface BudgetChangeFormProps {
  projectRef: string;
  /** Set once the project has a budget. The currency is fixed after the first version. */
  budgetCurrency?: string;
  /** The version the requester sees; 0 when the project has no budget yet. */
  baseVersion: number;
  /** Current amount in minor units, to refuse a no-op revision before the API does. */
  currentAmountMinor?: number;
  /** Why requests are blocked (for example governance frozen or one already pending). Null when allowed. */
  blockedReason: string | null;
}

type Field = "amount" | "currency" | "impact" | "reason";
type Errors = Partial<Record<Field, string>>;

const errorText = (err: unknown) => (err instanceof MoneyError ? err.message : "Check this value.");

/**
 * Requests a budget change. The API answers 202 with an approval; nothing changes until it is approved.
 * The Idempotency-Key is reused while the request body is unchanged, so a retry cannot create a second approval.
 */
export function BudgetChangeForm(props: BudgetChangeFormProps) {
  const { projectRef, budgetCurrency, baseVersion, currentAmountMinor, blockedReason } = props;
  const id = useId();
  const router = useRouter();
  const [amount, setAmount] = useState("");
  const [currency, setCurrency] = useState(budgetCurrency ?? "");
  const [impact, setImpact] = useState("");
  const [reason, setReason] = useState("");
  const [errors, setErrors] = useState<Errors>({});
  const [apiError, setApiError] = useState<string | null>(null);
  const [created, setCreated] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const keyRef = useRef<{ key: string; body: string | null }>({ key: newIdempotencyKey(), body: null });

  const check = (): { errors: Errors; input?: BudgetChangeInput } => {
    const e: Errors = {};
    const cur = (budgetCurrency ?? currency).trim().toUpperCase();
    if (!CURRENCY.test(cur)) {
      e.currency = "Enter a three-letter ISO 4217 code, for example EUR.";
    } else {
      try {
        assertEntryCurrency(cur);
      } catch (err) {
        e.currency = errorText(err);
      }
    }

    let minor: bigint | undefined;
    try {
      const parsed = parseMajorToMinor(amount);
      toWireMinor(parsed);
      minor = parsed;
    } catch (err) {
      e.amount = errorText(err);
    }
    if (minor !== undefined && currentAmountMinor !== undefined && minor === BigInt(currentAmountMinor)) {
      e.amount = "The amount must differ from the current budget.";
    }

    const imp = impact.trim();
    if (!imp) e.impact = "Describe the impact of this change.";
    else if (imp.length > IMPACT_MAX) e.impact = `Use at most ${IMPACT_MAX} characters.`;
    if (!reason.trim()) e.reason = "Give a reason for the change.";

    if (Object.keys(e).length > 0 || minor === undefined) return { errors: e };
    return {
      errors: e,
      input: {
        amountMinor: Number(minor),
        currency: cur,
        baseVersion,
        impactAssessment: imp,
        reason: reason.trim(),
      },
    };
  };

  const submit = (ev: React.FormEvent<HTMLFormElement>) => {
    ev.preventDefault();
    if (blockedReason || pending) return;
    const { errors: e, input } = check();
    setErrors(e);
    setApiError(null);
    if (!input) return;

    const body = JSON.stringify(input);
    if (keyRef.current.body !== body) keyRef.current = { key: newIdempotencyKey(), body };
    const key = keyRef.current.key;

    startTransition(async () => {
      const r = await requestBudgetChangeAction(projectRef, input, key);
      if (shouldRotateKey(r)) keyRef.current = { key: newIdempotencyKey(), body: null };
      if (!r.ok) {
        const suffix = r.error.correlationId ? ` (correlation ID ${r.error.correlationId})` : "";
        setApiError(`${r.error.message}${suffix}`);
        notifyFailure(r.error);
        return;
      }
      setCreated(r.data.id);
      setAmount("");
      setImpact("");
      setReason("");
      notifySuccess("Budget change requested.");
      router.refresh();
    });
  };

  const fixedCurrency = budgetCurrency !== undefined;
  const controlsOff = blockedReason !== null || pending;

  return (
    <form noValidate className="grid gap-4" onSubmit={submit}>
      {blockedReason ? <p className="text-sm text-muted-foreground">{blockedReason}</p> : null}
      <p className="text-sm text-muted-foreground">
        Requested from version {baseVersion}. The request is refused if the budget has changed since then.
      </p>

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="grid gap-2">
          <Label htmlFor={`${id}-amount`}>Amount (major units, up to 2 decimals)</Label>
          <Input
            id={`${id}-amount`}
            name="amount"
            inputMode="decimal"
            autoComplete="off"
            placeholder="1234.50"
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            disabled={controlsOff}
            aria-invalid={errors.amount ? true : undefined}
            aria-describedby={errors.amount ? `${id}-amount-err` : undefined}
          />
          {errors.amount ? <p id={`${id}-amount-err`} className="text-sm text-destructive">{errors.amount}</p> : null}
        </div>

        <div className="grid gap-2">
          <Label htmlFor={`${id}-currency`}>Currency (ISO 4217)</Label>
          <Input
            id={`${id}-currency`}
            name="currency"
            autoComplete="off"
            maxLength={3}
            placeholder="EUR"
            value={currency}
            onChange={(e) => setCurrency(e.target.value.toUpperCase())}
            disabled={fixedCurrency || controlsOff}
            aria-invalid={errors.currency ? true : undefined}
            aria-describedby={errors.currency ? `${id}-currency-err` : fixedCurrency ? `${id}-currency-hint` : undefined}
          />
          {fixedCurrency ? (
            <p id={`${id}-currency-hint`} className="text-xs text-muted-foreground">Fixed after the first version.</p>
          ) : null}
          {errors.currency ? <p id={`${id}-currency-err`} className="text-sm text-destructive">{errors.currency}</p> : null}
        </div>
      </div>

      <div className="grid gap-2">
        <Label htmlFor={`${id}-impact`}>Impact assessment (required, up to {IMPACT_MAX} characters)</Label>
        <Textarea
          id={`${id}-impact`}
          name="impact_assessment"
          rows={3}
          value={impact}
          onChange={(e) => setImpact(e.target.value)}
          disabled={controlsOff}
          aria-invalid={errors.impact ? true : undefined}
          aria-describedby={`${id}-impact-count${errors.impact ? ` ${id}-impact-err` : ""}`}
        />
        <div className="flex justify-between gap-2 text-xs text-muted-foreground">
          <span id={`${id}-impact-count`}>{impact.trim().length} of {IMPACT_MAX} characters</span>
        </div>
        {errors.impact ? <p id={`${id}-impact-err`} className="text-sm text-destructive">{errors.impact}</p> : null}
      </div>

      <div className="grid gap-2">
        <Label htmlFor={`${id}-reason`}>Reason (required)</Label>
        <Input
          id={`${id}-reason`}
          name="reason"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          disabled={controlsOff}
          aria-invalid={errors.reason ? true : undefined}
          aria-describedby={errors.reason ? `${id}-reason-err` : undefined}
        />
        {errors.reason ? <p id={`${id}-reason-err`} className="text-sm text-destructive">{errors.reason}</p> : null}
      </div>

      {apiError ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Budget change not requested</AlertTitle>
          <AlertDescription>{apiError}</AlertDescription>
        </Alert>
      ) : null}
      {created ? (
        <Alert role="status">
          <AlertTitle>Waiting for approval</AlertTitle>
          <AlertDescription>
            The budget changes only after an approver approves it. Approval{" "}
            <span className="font-mono text-xs">{created}</span>.{" "}
            <Link className="underline underline-offset-4" href="/approvals?status=">
              Open approvals
            </Link>
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" disabled={controlsOff}>
          {pending ? "Submitting..." : "Request budget change"}
        </Button>
      </div>
    </form>
  );
}
