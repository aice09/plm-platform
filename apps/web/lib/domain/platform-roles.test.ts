import { describe, expect, it } from "vitest";
import { canDecideApprovals, canViewOperations, isPlatformAdmin, navSections } from "@/lib/domain/platform-roles";

const hrefs = (roles: string[] | null) => navSections(roles).flatMap((s) => s.links.map((l) => l.href));

describe("navSections by platform_roles", () => {
  it("shows only the workspace links to a plain user", () => {
    expect(hrefs([])).toEqual(["/", "/projects"]);
    expect(hrefs(null)).toEqual(["/", "/projects"]);
  });

  it("adds Approvals for plm-approver and plm-security", () => {
    expect(hrefs(["plm-approver"])).toContain("/approvals");
    expect(hrefs(["plm-security"])).toContain("/approvals");
  });

  it("adds the read-only approval history for plm-auditor, not the decision queue alone", () => {
    expect(navSections(["plm-auditor"]).find((s) => s.title === "Audit")?.links).toEqual([
      { href: "/approvals?status=", label: "Approval history" },
    ]);
    expect(hrefs(["plm-auditor"])).not.toContain("/admin");
  });

  it("shows Administration only to plm-admin", () => {
    expect(hrefs(["plm-admin"])).toContain("/admin");
    expect(hrefs(["plm-approver", "plm-auditor"])).not.toContain("/admin");
  });

  it("lists Approvals once for a user who is both approver and auditor", () => {
    const all = hrefs(["plm-approver", "plm-auditor"]);
    expect(all.filter((h) => h === "/approvals")).toHaveLength(1);
  });

  it("ignores roles it does not know", () => {
    expect(hrefs(["plm-unknown"])).toEqual(["/", "/projects"]);
  });
});

describe("role gates", () => {
  it("isPlatformAdmin is true only for plm-admin", () => {
    expect(isPlatformAdmin(["plm-admin"])).toBe(true);
    expect(isPlatformAdmin(["plm-approver"])).toBe(false);
    expect(isPlatformAdmin(null)).toBe(false);
  });

  it("canDecideApprovals covers approver and security", () => {
    expect(canDecideApprovals(["plm-security"])).toBe(true);
    expect(canDecideApprovals(["plm-auditor"])).toBe(false);
  });
});

describe("Operations page access", () => {
  it("is open to plm-admin and plm-auditor only", () => {
    expect(canViewOperations(["plm-admin"])).toBe(true);
    expect(canViewOperations(["plm-auditor"])).toBe(true);
    expect(canViewOperations(["plm-approver", "plm-security"])).toBe(false);
    expect(canViewOperations(null)).toBe(false);
  });

  it("links Operations in the sidebar for administrators and auditors", () => {
    expect(hrefs(["plm-auditor"])).toContain("/admin/operations");
    expect(hrefs(["plm-admin"])).toContain("/admin/operations");
    expect(hrefs(["plm-approver"])).not.toContain("/admin/operations");
  });
});
