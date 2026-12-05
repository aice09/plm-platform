import { describe, expect, it } from "vitest";
import { canFreezeProject, projectManageLinks } from "@/lib/domain/manage-links";

const hrefs = (links: { href: string }[]) => links.map((l) => l.href);

// The freeze gate follows allowed_actions (the API decides), not project.lifecycle.
describe("freeze gate", () => {
  it("offers freeze only when allowed_actions lists it", () => {
    expect(canFreezeProject(["freeze", "hold"])).toBe(true);
    expect(canFreezeProject(["hold"])).toBe(false);
    expect(canFreezeProject([])).toBe(false);
    expect(canFreezeProject(null)).toBe(false);
  });

  it("gives an approver who may freeze the governance link with a freeze label", () => {
    const links = projectManageLinks("PRJ-1", ["project.read"], ["freeze"]);
    expect(links).toEqual([{ href: "/projects/PRJ-1/governance", label: "Freeze governance" }]);
  });

  it("does not offer freeze to a manager whose allowed_actions have no freeze", () => {
    const links = projectManageLinks("PRJ-1", ["project.read", "project.lifecycle"], ["hold", "cancel"]);
    expect(hrefs(links)).not.toContain("/projects/PRJ-1/governance");
    expect(links.map((l) => l.label)).toEqual(["Lifecycle actions"]);
  });

  it("does not open the governance link from project.lifecycle alone", () => {
    const links = projectManageLinks("PRJ-1", ["project.read", "project.lifecycle"], []);
    expect(hrefs(links)).not.toContain("/projects/PRJ-1/governance");
  });

  it("keeps Governance requests for governance.request holders", () => {
    const links = projectManageLinks("PRJ-1", ["governance.request"], []);
    expect(links).toEqual([{ href: "/projects/PRJ-1/governance", label: "Governance requests" }]);
  });

  it("does not list a lifecycle entry when freeze is the only action", () => {
    const links = projectManageLinks("PRJ-1", ["project.lifecycle"], ["freeze"]);
    expect(links.map((l) => l.label)).not.toContain("Lifecycle actions");
  });
});
