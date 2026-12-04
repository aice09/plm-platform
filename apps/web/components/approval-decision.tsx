"use client";

import { decideApprovalAction } from "@/app/(app)/actions";
import { ActionDialog } from "@/components/action-dialog";

/** Approve and reject for one pending approval. The API enforces who may decide (and SoD). */
export function ApprovalDecision({ approvalId, label }: { approvalId: string; label: string }) {
  return (
    <div className="flex flex-wrap gap-2">
      <ActionDialog
        triggerLabel="Approve"
        title={`Approve: ${label}`}
        description="Approving applies the change. The reason is optional but recorded."
        confirmLabel="Approve"
        successMessage="Approval recorded."
        reasonRequired={false}
        onConfirm={(reason) => decideApprovalAction(approvalId, "approve", reason)}
      />
      <ActionDialog
        triggerLabel="Reject"
        title={`Reject: ${label}`}
        description="Rejecting stops the change. A reason is required."
        confirmLabel="Reject"
        successMessage="Rejection recorded."
        reasonRequired
        variant="destructive"
        onConfirm={(reason) => decideApprovalAction(approvalId, "reject", reason)}
      />
    </div>
  );
}
