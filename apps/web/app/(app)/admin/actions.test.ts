import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  clearOrganizationOwnerAction,
  createDirectoryDepartmentAction,
  createDirectoryOrganizationAction,
  createDirectoryUserAction,
  createRoleAction,
  deleteRoleAction,
  replaceApprovalPolicyAction,
  replaceDirectoryDepartmentAction,
  replaceDirectoryOrganizationAction,
  replaceDirectoryUserAction,
  replaceRoleAction,
  requestDirectorySyncAction,
  setDirectorySourceAction,
  setOrganizationOwnerAction,
} from "@/app/(app)/admin/actions";

// Administration calls go to documented /v1/admin paths. The reason is always in the JSON body
// (never the query string), and none of these endpoints takes If-Match.
const { plm } = vi.hoisted(() => ({ plm: vi.fn() }));
vi.mock("@/lib/api/server", () => ({ plm }));

beforeEach(() => {
  plm.mockReset();
  plm.mockResolvedValue({});
});

describe("clearOrganizationOwnerAction", () => {
  it("sends DELETE with the reason in a JSON body and no query string", async () => {
    await clearOrganizationOwnerAction("org-1", "left the organization");
    expect(plm).toHaveBeenCalledWith("/v1/admin/organizations/org-1/owner", {
      method: "DELETE",
      body: { reason: "left the organization" },
    });
    const opts = plm.mock.calls[0]?.[1] as Record<string, unknown>;
    expect(opts).not.toHaveProperty("query");
    expect(opts).not.toHaveProperty("ifMatch");
  });

  it("encodes the organization ID and refuses dot segments", async () => {
    await clearOrganizationOwnerAction("a/b", "r");
    expect(plm.mock.calls[0]?.[0]).toBe("/v1/admin/organizations/a%2Fb/owner");
    await expect(clearOrganizationOwnerAction("..", "r")).rejects.toThrow("invalid path segment");
  });
});

describe("requestDirectorySyncAction", () => {
  it("sends POST to the sync endpoint with no body and no reason", async () => {
    plm.mockResolvedValue({ id: "run-1", status: "REQUESTED" });
    const result = await requestDirectorySyncAction();
    expect(plm).toHaveBeenCalledWith("/v1/admin/directory/sync", { method: "POST" });
    expect(result).toEqual({ ok: true, data: { id: "run-1", status: "REQUESTED" } });
  });
});

describe("setOrganizationOwnerAction", () => {
  it("sends PUT with the user and the reason as JSON", async () => {
    await setOrganizationOwnerAction("org-1", "user-9", "new head of organization");
    expect(plm).toHaveBeenCalledWith("/v1/admin/organizations/org-1/owner", {
      method: "PUT",
      body: { user_id: "user-9", reason: "new head of organization" },
    });
  });
});

describe("role actions", () => {
  const input = { name: "Reviewer", permissions: ["project.read"], externalAllowed: true, reason: "pilot" };

  it("creates a role with POST and the key in the body", async () => {
    await createRoleAction({ ...input, key: "reviewer" });
    expect(plm).toHaveBeenCalledWith("/v1/admin/roles", {
      method: "POST",
      body: { key: "reviewer", name: "Reviewer", permissions: ["project.read"], external_allowed: true, reason: "pilot" },
    });
  });

  it("replaces a role with PUT, carrying the key in the path only", async () => {
    await replaceRoleAction("reviewer", input);
    expect(plm).toHaveBeenCalledWith("/v1/admin/roles/reviewer", {
      method: "PUT",
      body: { name: "Reviewer", permissions: ["project.read"], external_allowed: true, reason: "pilot" },
    });
  });

  it("deletes a role with DELETE and the reason in a JSON body", async () => {
    await deleteRoleAction("reviewer", "no longer used");
    expect(plm).toHaveBeenCalledWith("/v1/admin/roles/reviewer", { method: "DELETE", body: { reason: "no longer used" } });
  });
});

describe("replaceApprovalPolicyAction", () => {
  it("sends PUT with the steps and reason", async () => {
    await replaceApprovalPolicyAction("project.close", [{ role: "plm-approver", quorum: 2 }], "two approvers");
    expect(plm).toHaveBeenCalledWith("/v1/admin/approval-policies/project.close", {
      method: "PUT",
      body: { steps: [{ role: "plm-approver", quorum: 2 }], reason: "two approvers" },
    });
  });
});

describe("local directory actions (ORG-5)", () => {
  it("creates an organization with POST and the name and reason only", async () => {
    await createDirectoryOrganizationAction({ name: "Gamma", reason: "new organization" });
    expect(plm).toHaveBeenCalledWith("/v1/admin/directory/organizations", {
      method: "POST",
      body: { name: "Gamma", reason: "new organization" },
    });
  });

  it("replaces an organization with PUT: the ID in the path, the active flag in the body", async () => {
    await replaceDirectoryOrganizationAction("org-1", { name: "Gamma", active: false, reason: "closed" });
    expect(plm).toHaveBeenCalledWith("/v1/admin/directory/organizations/org-1", {
      method: "PUT",
      body: { name: "Gamma", active: false, reason: "closed" },
    });
  });

  it("creates and replaces departments with the organization in the body", async () => {
    await createDirectoryDepartmentAction({ organizationId: "org-1", name: "Labs", reason: "new department" });
    expect(plm).toHaveBeenLastCalledWith("/v1/admin/directory/departments", {
      method: "POST",
      body: { organization_id: "org-1", name: "Labs", reason: "new department" },
    });
    await replaceDirectoryDepartmentAction("dept-1", { organizationId: "org-2", name: "Labs", active: true, reason: "move" });
    expect(plm).toHaveBeenLastCalledWith("/v1/admin/directory/departments/dept-1", {
      method: "PUT",
      body: { organization_id: "org-2", name: "Labs", active: true, reason: "move" },
    });
  });

  it("creates a user with snake_case fields, and replaces one without sending a username", async () => {
    await createDirectoryUserAction({
      username: "gina",
      displayName: "Gina Ruiz",
      departmentId: "dept-1",
      relationship: "INTERNAL",
      reason: "new hire",
    });
    expect(plm).toHaveBeenLastCalledWith("/v1/admin/directory/users", {
      method: "POST",
      body: { username: "gina", display_name: "Gina Ruiz", department_id: "dept-1", relationship: "INTERNAL", reason: "new hire" },
    });
    await replaceDirectoryUserAction("user-1", {
      displayName: "Gina Ruiz",
      departmentId: "dept-1",
      relationship: "EXTERNAL",
      active: false,
      reason: "left",
    });
    const put = plm.mock.lastCall?.[1] as { method: string; body: Record<string, unknown> };
    expect(plm.mock.lastCall?.[0]).toBe("/v1/admin/directory/users/user-1");
    expect(put.method).toBe("PUT");
    expect(put.body).not.toHaveProperty("username");
    expect(put.body).toMatchObject({ display_name: "Gina Ruiz", active: false, reason: "left" });
  });

  it("refuses dot segments in the ID", async () => {
    await expect(
      replaceDirectoryUserAction("..", { displayName: "x", departmentId: "d", relationship: "INTERNAL", active: true, reason: "r" }),
    ).rejects.toThrow("invalid path segment");
  });
});

describe("setDirectorySourceAction", () => {
  const base = {
    mode: "ldap" as const,
    url: "ldaps://directory.example.test",
    bindDn: "cn=sync,dc=example,dc=test",
    baseDn: "dc=example,dc=test",
    caPem: "-----BEGIN CERTIFICATE-----",
    reason: "connect the directory",
  };

  it("sends the password only when one was typed, so an empty field keeps the stored one", async () => {
    await setDirectorySourceAction({ ...base, bindPassword: undefined });
    const body = plm.mock.calls[0]?.[1] as { body: Record<string, unknown> };
    expect(plm.mock.calls[0]?.[0]).toBe("/v1/admin/directory/source");
    expect(body.body).not.toHaveProperty("bind_password");
    expect(body.body).toMatchObject({ mode: "ldap", bind_dn: base.bindDn, base_dn: base.baseDn, reason: base.reason });

    await setDirectorySourceAction({ ...base, bindPassword: "new-secret" });
    const withPassword = plm.mock.calls[1]?.[1] as { method: string; body: Record<string, unknown> };
    expect(withPassword.method).toBe("PUT");
    expect(withPassword.body.bind_password).toBe("new-secret");
  });
});
