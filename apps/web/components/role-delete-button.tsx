"use client";

import { deleteRoleAction } from "@/app/(app)/admin/actions";
import { ActionDialog } from "@/components/action-dialog";

/** Deletes a configurable role. The API refuses while a membership still holds it (409). */
export function RoleDeleteButton({ roleKey, roleName }: { roleKey: string; roleName: string }) {
  return (
    <ActionDialog
      triggerLabel={`Delete ${roleName}`}
      title={`Delete role ${roleName}`}
      description="Only a role that no membership holds can be deleted. The deletion is audited."
      confirmLabel="Delete role"
      successMessage="Role deleted."
      reasonRequired={false}
      variant="destructive"
      onConfirm={(reason) => deleteRoleAction(roleKey, reason ?? "")}
    />
  );
}
