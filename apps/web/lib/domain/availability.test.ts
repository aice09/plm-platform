import { describe, expect, it } from "vitest";
import { explainUnavailable } from "@/lib/domain/availability";
import type { ProjectView } from "@/lib/api/types";

const base = {
  status: "ACTIVE",
  governance_frozen: false,
  allowed_actions: ["hold"],
  permissions: ["project.read", "project.lifecycle"],
} as unknown as ProjectView;

describe("explainUnavailable", () => {
  it("explains a missing lifecycle permission instead of listing statuses", () => {
    const out = explainUnavailable({ ...base, permissions: ["project.read"], allowed_actions: null } as unknown as ProjectView);
    expect(out).toHaveLength(1);
    expect(out[0]?.reason).toMatch(/does not include lifecycle changes/);
  });

  it("names the freeze reason when governance is frozen", () => {
    const out = explainUnavailable({ ...base, governance_frozen: true, freeze_reason: "audit" } as unknown as ProjectView);
    expect(out.some((u) => u.reason.includes("Governance is frozen: audit"))).toBe(true);
  });

  it("lists actions the status would allow but the API did not offer, with governed ones flagged", () => {
    const out = explainUnavailable({ ...base, status: "SUSPENDED", allowed_actions: [] } as unknown as ProjectView);
    const reinstate = out.find((u) => u.action === "reinstate");
    expect(reinstate?.reason).toMatch(/governance decision/);
  });

  it("does not list actions that are allowed", () => {
    const out = explainUnavailable({ ...base, allowed_actions: ["hold", "start_closure"] } as unknown as ProjectView);
    expect(out.find((u) => u.action === "hold")).toBeUndefined();
  });
});
