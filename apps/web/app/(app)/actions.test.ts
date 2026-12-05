import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  addMemberAction,
  decideApprovalAction,
  decideProposalAction,
  freezeAction,
  lifecycleAction,
  removeMemberAction,
  requestChangeAction,
} from "@/app/(app)/actions";

// SEC-39: every call to an endpoint that requires If-Match must send the version the caller
// already has. The API refuses the write with 428 without it, so dropping it breaks the UI.
const { plm } = vi.hoisted(() => ({ plm: vi.fn() }));
vi.mock("@/lib/api/server", () => ({ plm }));

beforeEach(() => {
  plm.mockReset();
  plm.mockResolvedValue({});
});

describe("governed calls send If-Match", () => {
  // Distinct versions per call, so a hard-coded value cannot pass.
  const governed: Array<{ name: string; call: () => Promise<unknown>; version: number; path: string }> = [
    { name: "lifecycleAction", call: () => lifecycleAction("p1", 7, "hold", "why"), version: 7, path: "/v1/projects/p1/hold" },
    { name: "decideProposalAction approve", call: () => decideProposalAction("p1", 11, "approve", "ok"), version: 11, path: "/v1/projects/p1/approve" },
    { name: "decideProposalAction reject", call: () => decideProposalAction("p1", 12, "reject", "no"), version: 12, path: "/v1/projects/p1/reject" },
    { name: "freezeAction", call: () => freezeAction("p1", 13, "audit"), version: 13, path: "/v1/projects/p1/freeze" },
    { name: "decideApprovalAction approve", call: () => decideApprovalAction("a1", 21, "approve", "ok"), version: 21, path: "/v1/approvals/a1/decision" },
    { name: "decideApprovalAction reject", call: () => decideApprovalAction("a1", 22, "reject", "no"), version: 22, path: "/v1/approvals/a1/decision" },
    {
      name: "removeMemberAction",
      call: () => removeMemberAction("p1", "m1", 4, "left the project"),
      version: 4,
      path: "/v1/projects/p1/members/m1",
    },
  ];

  it.each(governed)("$name sends the version it was given as If-Match", async ({ call, version, path }) => {
    await call();
    expect(plm).toHaveBeenCalledTimes(1);
    const [calledPath, opts] = plm.mock.calls[0] as [string, object];
    expect(calledPath).toBe(path);
    expect(opts).toMatchObject({ ifMatch: version });
  });
});

describe("calls without a version keep sending no If-Match", () => {
  // Creates and change-requests have no existing version to compare (see the openapi If-Match description).
  const creates: Array<{ name: string; call: () => Promise<unknown> }> = [
    {
      name: "addMemberAction",
      call: () => addMemberAction({ projectRef: "p1", userId: "u1", role: "contributor" }),
    },
    {
      name: "requestChangeAction",
      call: () => requestChangeAction("p1", "project.close", {}, "done"),
    },
  ];

  it.each(creates)("$name does not send If-Match", async ({ call }) => {
    await call();
    expect(plm.mock.calls[0]?.[1]).not.toHaveProperty("ifMatch");
  });
});
