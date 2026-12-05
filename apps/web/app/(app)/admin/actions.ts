"use server";

import { runAction, type ActionResult } from "@/lib/api/action";
import { plm } from "@/lib/api/server";
import type { ApprovalKind, ApprovalStep, OrganizationOwner, PolicyView, Role } from "@/lib/api/types";

// Administration mutations. Each one calls a documented /v1/admin endpoint; the API checks
// plm-admin and writes the audit row. None of these endpoints takes If-Match.

// Only the segment encoding matters here: fetch resolves "." and "..", so refuse them.
const enc = (segment: string): string => {
  if (segment === "" || segment === "." || segment === "..") throw new Error("invalid path segment");
  return encodeURIComponent(segment);
};

export interface RoleInput {
  key?: string;
  name: string;
  permissions: string[];
  externalAllowed: boolean;
  reason: string;
}

/** PUT /v1/admin/approval-policies/{kind}. Approvals opened after this use the new steps. */
export async function replaceApprovalPolicyAction(
  kind: ApprovalKind,
  steps: ApprovalStep[],
  reason: string,
): Promise<ActionResult<PolicyView>> {
  return runAction(() =>
    plm<PolicyView>(`/v1/admin/approval-policies/${enc(kind)}`, { method: "PUT", body: { steps, reason } }),
  );
}

/** POST /v1/admin/roles. The key is required when creating. */
export async function createRoleAction(input: RoleInput): Promise<ActionResult<Role>> {
  return runAction(() =>
    plm<Role>("/v1/admin/roles", {
      method: "POST",
      body: {
        key: input.key,
        name: input.name,
        permissions: input.permissions,
        external_allowed: input.externalAllowed,
        reason: input.reason,
      },
    }),
  );
}

/** PUT /v1/admin/roles/{key}. The path carries the key, so the body does not. */
export async function replaceRoleAction(key: string, input: RoleInput): Promise<ActionResult<Role>> {
  return runAction(() =>
    plm<Role>(`/v1/admin/roles/${enc(key)}`, {
      method: "PUT",
      body: {
        name: input.name,
        permissions: input.permissions,
        external_allowed: input.externalAllowed,
        reason: input.reason,
      },
    }),
  );
}

/** DELETE /v1/admin/roles/{key}. The reason travels in a JSON body (OptionalReason). */
export async function deleteRoleAction(key: string, reason: string): Promise<ActionResult<void>> {
  return runAction(() => plm<void>(`/v1/admin/roles/${enc(key)}`, { method: "DELETE", body: { reason } }));
}

/** PUT /v1/admin/organizations/{org_id}/owner. Replaces any current owner. */
export async function setOrganizationOwnerAction(
  orgId: string,
  userId: string,
  reason: string,
): Promise<ActionResult<OrganizationOwner>> {
  return runAction(() =>
    plm<OrganizationOwner>(`/v1/admin/organizations/${enc(orgId)}/owner`, {
      method: "PUT",
      body: { user_id: userId, reason },
    }),
  );
}

/** POST /v1/admin/directory/sync: asks the worker to sync now. No reason is required. Answers the run id. */
export async function requestDirectorySyncAction(): Promise<ActionResult<{ id: string; status: string }>> {
  return runAction(() => plm<{ id: string; status: string }>("/v1/admin/directory/sync", { method: "POST" }));
}

/** DELETE /v1/admin/organizations/{org_id}/owner. The reason travels in a JSON body. */
export async function clearOrganizationOwnerAction(orgId: string, reason: string): Promise<ActionResult<void>> {
  return runAction(() => plm<void>(`/v1/admin/organizations/${enc(orgId)}/owner`, { method: "DELETE", body: { reason } }));
}
