import { describe, expect, it } from "vitest";
import type { ChecklistItem, ClosureChecklist } from "@/lib/api/types";
import { blockingFailures, checklistKeyLabel, checklistStatusLabel, checklistStatusVariant } from "@/lib/domain/closure";

const item = (over: Partial<ChecklistItem>): ChecklistItem => ({
  key: "resources",
  source: "rms",
  blocking: true,
  status: "pass",
  reason: "",
  ...over,
});

describe("closure checklist status mapping", () => {
  it("labels every API status as text", () => {
    expect(checklistStatusLabel("pass")).toBe("Pass");
    expect(checklistStatusLabel("fail")).toBe("Fail");
    expect(checklistStatusLabel("not_checked")).toBe("Not checked");
    expect(checklistStatusLabel("manual")).toBe("Manual");
  });

  it("maps fail to the destructive variant and the rest to neutral variants", () => {
    expect(checklistStatusVariant("fail")).toBe("destructive");
    expect(checklistStatusVariant("pass")).toBe("secondary");
    expect(checklistStatusVariant("manual")).toBe("outline");
  });

  it("falls back for unknown statuses and keys, including prototype names", () => {
    expect(checklistStatusLabel("some_new_status")).toBe("Some New Status");
    expect(checklistStatusLabel("constructor")).toBe("Constructor");
    expect(checklistStatusVariant("constructor")).toBe("outline");
    expect(checklistKeyLabel("access_and_grants")).toBe("Access and external grants");
    expect(checklistKeyLabel("constructor")).toBe("Constructor");
  });
});

describe("blockingFailures", () => {
  it("returns only failing blocking items, never not_checked or manual ones", () => {
    const checklist: ClosureChecklist = {
      project_id: "p",
      code: "PRJ-1",
      status: "CLOSING",
      closable: false,
      blocking: ["resources"],
      items: [
        item({ key: "resources", status: "fail", reason: "2 allocated" }),
        item({ key: "deliverables", blocking: false, status: "fail" }),
        item({ key: "commitments", blocking: false, status: "manual" }),
        item({ key: "pending_approvals", status: "not_checked" }),
        item({ key: "access_and_grants", status: "pass" }),
      ],
    };
    expect(blockingFailures(checklist).map((i) => i.key)).toEqual(["resources"]);
  });

  it("treats null items as empty", () => {
    const checklist: ClosureChecklist = {
      project_id: "p",
      code: "PRJ-1",
      status: "CLOSING",
      closable: true,
      blocking: null,
      items: null,
    };
    expect(blockingFailures(checklist)).toEqual([]);
  });
});
