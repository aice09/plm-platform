import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AdminGate } from "@/components/admin-gate";
import { getMe } from "@/lib/api/endpoints";
import type { Me } from "@/lib/api/types";

vi.mock("@/lib/api/endpoints", () => ({ getMe: vi.fn() }));

const me = vi.mocked(getMe);

function meWith(roles: string[]): Me {
  return {
    user_id: "u1",
    username: "someone",
    relationship: "INTERNAL",
    organization_id: "o1",
    department_id: "d1",
    active: true,
    platform_roles: roles,
  };
}

// AdminGate is an async server component: call it and render the element it returns.
async function renderGate() {
  render(await AdminGate({ children: <p>admin content</p> }));
}

beforeEach(() => me.mockReset());
afterEach(cleanup);

describe("AdminGate", () => {
  it("shows the children to plm-admin", async () => {
    me.mockResolvedValue(meWith(["plm-admin"]));
    await renderGate();
    expect(screen.getByText("admin content")).toBeInTheDocument();
  });

  it.each([[["plm-approver"]], [["plm-auditor"]], [[]]])("says not authorized for roles %j", async (roles) => {
    me.mockResolvedValue(meWith(roles));
    await renderGate();
    expect(screen.getByText("Not authorized")).toBeInTheDocument();
    expect(screen.queryByText("admin content")).not.toBeInTheDocument();
  });
});
