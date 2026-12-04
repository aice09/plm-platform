"use client";

import { removeMemberAction } from "@/app/(app)/actions";
import { ActionDialog } from "@/components/action-dialog";

export function MemberRemoveButton({ projectRef, membershipId, personRef }: { projectRef: string; membershipId: string; personRef: string }) {
  return (
    <ActionDialog
      triggerLabel="Remove"
      title="Remove member"
      description={`Ends ${personRef}'s membership now. A reason is required and is kept in the project history.`}
      confirmLabel="Remove member"
      successMessage="Member removed."
      reasonRequired
      variant="destructive"
      onConfirm={(reason) => removeMemberAction(projectRef, membershipId, reason ?? "")}
    />
  );
}
