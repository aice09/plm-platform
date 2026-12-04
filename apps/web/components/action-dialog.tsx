"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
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
import type { ActionResult } from "@/lib/api/action";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

export interface ActionDialogProps {
  triggerLabel: string;
  title: string;
  description: string;
  confirmLabel: string;
  successMessage: string;
  reasonRequired: boolean;
  /** Called with the trimmed reason (undefined when empty and optional). */
  onConfirm: (reason: string | undefined) => Promise<ActionResult<unknown>>;
  variant?: "default" | "destructive" | "outline" | "secondary";
  disabled?: boolean;
  disabledReason?: string;
  onDone?: () => void;
}

/**
 * Button that opens a dialog asking for a reason, then runs the action. Failures stay
 * open with the API message and correlation id, and are also raised as toasts.
 */
export function ActionDialog(props: ActionDialogProps) {
  const { triggerLabel, title, description, confirmLabel, successMessage, reasonRequired, onConfirm } = props;
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const router = useRouter();
  const reasonId = useId();
  const descId = useId();

  const submit = (form: HTMLFormElement) => {
    const data = new FormData(form);
    const reason = String(data.get("reason") ?? "").trim();
    if (reasonRequired && !reason) {
      setError("A reason is required for this action.");
      return;
    }
    setError(null);
    startTransition(async () => {
      const result = await onConfirm(reason || undefined);
      if (result.ok) {
        notifySuccess(successMessage);
        setOpen(false);
        props.onDone?.();
        router.refresh();
      } else {
        const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
        setError(`${result.error.message}${suffix}`);
        notifyFailure(result.error);
      }
    });
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !pending && setOpen(next)}>
      <DialogTrigger asChild>
        <Button variant={props.variant ?? "outline"} size="sm" disabled={props.disabled}
          title={props.disabled ? props.disabledReason : undefined}>
          {triggerLabel}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription id={descId}>{description}</DialogDescription>
        </DialogHeader>
        <form
          noValidate
          aria-describedby={descId}
          onSubmit={(e) => {
            e.preventDefault();
            submit(e.currentTarget);
          }}
          className="grid gap-4"
        >
          <div className="grid gap-2">
            <Label htmlFor={reasonId}>
              Reason{reasonRequired ? " (required)" : " (optional)"}
            </Label>
            <Textarea id={reasonId} name="reason" rows={3} aria-required={reasonRequired}
              aria-invalid={error ? true : undefined} />
          </div>
          {error ? (
            <Alert variant="destructive" role="alert">
              <AlertTitle>Action not completed</AlertTitle>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" variant={props.variant === "destructive" ? "destructive" : "default"} disabled={pending}>
              {pending ? "Working..." : confirmLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
