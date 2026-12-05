"use client";

import { decideProposalAction, lifecycleAction, requestChangeAction } from "@/app/(app)/actions";
import { ActionDialog } from "@/components/action-dialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { ACTION_META } from "@/lib/domain/lifecycle";
import { checklistKeyLabel } from "@/lib/domain/closure";
import type { Unavailable } from "@/lib/domain/availability";
import type { ApprovalKind, ChecklistItem, ProjectAction } from "@/lib/api/types";

export interface LifecycleActionsProps {
  projectRef: string;
  version: number;
  allowedActions: ProjectAction[];
  unavailable: Unavailable[];
  /** Closure checklist facts for the project. Omitted when the viewer cannot read the checklist. */
  closure?: { closable: boolean; failing: ChecklistItem[] };
}

const DESTRUCTIVE: ProjectAction[] = ["cancel", "suspend", "reject", "abort_closure"];

/**
 * Offers only the actions the API lists in allowed_actions. Governed actions are routed
 * to their governed paths (proposal decision or change request), never sent as direct
 * lifecycle calls, which the API would refuse.
 */
export function LifecycleActions({ projectRef, version, allowedActions, unavailable, closure }: LifecycleActionsProps) {
  const actions = allowedActions.filter((a) => !ACTION_META[a].hidden);
  // The API refuses a close request (409) while a blocking item fails; say which ones up front.
  // Close is only in allowed_actions while the project is CLOSING, where the request is meaningful.
  const refusals = closure && !closure.closable && allowedActions.includes("close") ? closure.failing : [];
  const refusalNote =
    refusals.length > 0
      ? ` Refused for now: ${refusals.map((i) => checklistKeyLabel(i.key)).join(", ")}.`
      : "";

  return (
    <div className="grid gap-4">
      {actions.length === 0 ? (
        <p className="text-sm text-muted-foreground">No lifecycle action is available right now.</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          {actions.map((action) => {
            const meta = ACTION_META[action];
            if (meta.governed === "proposal") {
              const decision = action === "approve" ? "approve" : "reject";
              return (
                <ActionDialog
                  key={action}
                  triggerLabel={meta.label}
                  title={`${meta.label} proposal`}
                  description="Records your decision on the pending proposal approval. Separation of duties is enforced by the API."
                  confirmLabel={meta.label}
                  successMessage={`Proposal ${decision === "approve" ? "approved" : "rejected"}.`}
                  reasonRequired={meta.requiresReason}
                  variant={DESTRUCTIVE.includes(action) ? "destructive" : "default"}
                  onConfirm={(reason) => decideProposalAction(projectRef, version, decision, reason)}
                />
              );
            }
            if (meta.governed === "change-request" && meta.kind) {
              const kind = meta.kind as ApprovalKind;
              return (
                <ActionDialog
                  key={action}
                  triggerLabel={`Request: ${meta.label}`}
                  title={`Request ${meta.label.toLowerCase()}`}
                  description={`This is a governed change. It opens an approval request; the project changes only after an approver decides.${
                    action === "close" ? refusalNote : ""
                  }`}
                  confirmLabel="Submit request"
                  successMessage="Change request opened. It waits for approval."
                  reasonRequired={meta.requiresReason}
                  onConfirm={(reason) => requestChangeAction(projectRef, kind, {}, reason)}
                />
              );
            }
            return (
              <ActionDialog
                key={action}
                triggerLabel={meta.label}
                title={meta.label}
                description={`Applies "${meta.label}" to this project. The reason is recorded in the project history.`}
                confirmLabel={meta.label}
                successMessage={`${meta.label} applied.`}
                reasonRequired={meta.requiresReason}
                variant={DESTRUCTIVE.includes(action) ? "destructive" : "outline"}
                onConfirm={(reason) => lifecycleAction(projectRef, version, action, reason)}
              />
            );
          })}
        </div>
      )}

      {refusals.length > 0 ? (
        <section aria-labelledby="closure-refusal-heading" className="grid gap-2">
          <h3 id="closure-refusal-heading" className="text-sm font-medium">
            Why a close request is refused
          </h3>
          <ul className="grid gap-2">
            {refusals.map((i) => (
              <li key={i.key}>
                <Alert variant="destructive">
                  <AlertTitle>{checklistKeyLabel(i.key)}: fail</AlertTitle>
                  <AlertDescription>{i.reason || "No reason given."}</AlertDescription>
                </Alert>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {unavailable.length > 0 ? (
        <section aria-labelledby="unavailable-heading" className="grid gap-2">
          <h3 id="unavailable-heading" className="text-sm font-medium">
            Why other actions are unavailable
          </h3>
          <ul className="grid gap-2">
            {unavailable.map((u) => (
              <li key={`${u.action}-${u.label}`}>
                <Alert>
                  <AlertTitle>{u.label}</AlertTitle>
                  <AlertDescription>{u.reason}</AlertDescription>
                </Alert>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  );
}
