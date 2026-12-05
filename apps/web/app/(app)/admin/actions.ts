"use server";

import { runAction, type ActionResult } from "@/lib/api/action";
import { plm } from "@/lib/api/server";
import type {
  ApprovalKind,
  ApprovalStep,
  Department,
  DirectorySource,
  DirectoryUser,
  Organization,
  OrganizationOwner,
  PolicyView,
  Role,
} from "@/lib/api/types";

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

export interface DirectorySourceInput {
  mode: "ldap" | "local";
  url: string;
  bindDn: string;
  baseDn: string;
  caPem: string;
  /** Omitted or empty keeps the stored password (the API refuses an empty value). */
  bindPassword?: string;
  reason: string;
}

/**
 * PUT /v1/admin/directory/source. bind_password is sent only when a new one was typed, so the stored password is
 * kept otherwise. The password is never returned: the result is the source view, with password_set.
 */
export async function setDirectorySourceAction(input: DirectorySourceInput): Promise<ActionResult<DirectorySource>> {
  const body: Record<string, string> = {
    mode: input.mode,
    url: input.url,
    bind_dn: input.bindDn,
    base_dn: input.baseDn,
    ca_pem: input.caPem,
    reason: input.reason,
  };
  if (input.bindPassword) body.bind_password = input.bindPassword;
  return runAction(() => plm<DirectorySource>("/v1/admin/directory/source", { method: "PUT", body }));
}

// Local directory administration (ORG-5). The API refuses every write unless the directory source is local.
// Nothing is deleted: active false deactivates. Each write is audited with its reason.

export interface LocalOrganizationInput {
  name: string;
  reason: string;
}

export interface LocalOrganizationUpdate extends LocalOrganizationInput {
  active: boolean;
}

export interface LocalDepartmentInput {
  organizationId: string;
  name: string;
  reason: string;
}

export interface LocalDepartmentUpdate extends LocalDepartmentInput {
  active: boolean;
}

export interface LocalUserInput {
  username: string;
  displayName: string;
  departmentId: string;
  relationship: "INTERNAL" | "EXTERNAL" | "RESEARCHER";
  reason: string;
}

export interface LocalUserUpdate {
  displayName: string;
  departmentId: string;
  relationship: "INTERNAL" | "EXTERNAL" | "RESEARCHER";
  active: boolean;
  reason: string;
}

/** POST /v1/admin/directory/organizations. */
export async function createDirectoryOrganizationAction(input: LocalOrganizationInput): Promise<ActionResult<Organization>> {
  return runAction(() =>
    plm<Organization>("/v1/admin/directory/organizations", { method: "POST", body: { name: input.name, reason: input.reason } }),
  );
}

/** PUT /v1/admin/directory/organizations/{id}. */
export async function replaceDirectoryOrganizationAction(id: string, input: LocalOrganizationUpdate): Promise<ActionResult<Organization>> {
  return runAction(() =>
    plm<Organization>(`/v1/admin/directory/organizations/${enc(id)}`, {
      method: "PUT",
      body: { name: input.name, active: input.active, reason: input.reason },
    }),
  );
}

/** POST /v1/admin/directory/departments. */
export async function createDirectoryDepartmentAction(input: LocalDepartmentInput): Promise<ActionResult<Department>> {
  return runAction(() =>
    plm<Department>("/v1/admin/directory/departments", {
      method: "POST",
      body: { organization_id: input.organizationId, name: input.name, reason: input.reason },
    }),
  );
}

/** PUT /v1/admin/directory/departments/{id}. Moving it to another organization moves its users. */
export async function replaceDirectoryDepartmentAction(id: string, input: LocalDepartmentUpdate): Promise<ActionResult<Department>> {
  return runAction(() =>
    plm<Department>(`/v1/admin/directory/departments/${enc(id)}`, {
      method: "PUT",
      body: { organization_id: input.organizationId, name: input.name, active: input.active, reason: input.reason },
    }),
  );
}

/** POST /v1/admin/directory/users. The username is set here and never changes. */
export async function createDirectoryUserAction(input: LocalUserInput): Promise<ActionResult<DirectoryUser>> {
  return runAction(() =>
    plm<DirectoryUser>("/v1/admin/directory/users", {
      method: "POST",
      body: {
        username: input.username,
        display_name: input.displayName,
        department_id: input.departmentId,
        relationship: input.relationship,
        reason: input.reason,
      },
    }),
  );
}

/** PUT /v1/admin/directory/users/{id}. The username is not sent: it is fixed after creation. */
export async function replaceDirectoryUserAction(id: string, input: LocalUserUpdate): Promise<ActionResult<DirectoryUser>> {
  return runAction(() =>
    plm<DirectoryUser>(`/v1/admin/directory/users/${enc(id)}`, {
      method: "PUT",
      body: {
        display_name: input.displayName,
        department_id: input.departmentId,
        relationship: input.relationship,
        active: input.active,
        reason: input.reason,
      },
    }),
  );
}

/** DELETE /v1/admin/organizations/{org_id}/owner. The reason travels in a JSON body. */
export async function clearOrganizationOwnerAction(orgId: string, reason: string): Promise<ActionResult<void>> {
  return runAction(() => plm<void>(`/v1/admin/organizations/${enc(orgId)}/owner`, { method: "DELETE", body: { reason } }));
}
