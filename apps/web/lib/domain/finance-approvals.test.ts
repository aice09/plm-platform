import { describe, expect, it } from "vitest";
import { approvalKindLabel, summarizeFinancePayload } from "@/lib/domain/finance-approvals";

describe("finance approval summaries", () => {
  it("labels the finance kinds and leaves other kinds unchanged", () => {
    expect(approvalKindLabel("finance.budget_change")).toBe("Budget change");
    expect(approvalKindLabel("finance.cost_allocation")).toBe("Cost allocation");
    expect(approvalKindLabel("project.close")).toBe("project.close");
  });

  it("summarizes a budget change with amount, previous amount and delta from string payload values", () => {
    const lines = summarizeFinancePayload("finance.budget_change", {
      amount_minor: "150000",
      previous_amount_minor: "100000",
      delta_minor: "50000",
      currency: "EUR",
      base_version: "1",
      impact_assessment: "Adds the second phase.",
    });
    expect(lines).toEqual(["Amount: 1,500.00 EUR", "Previous: 1,000.00 EUR", "Delta: +500.00 EUR"]);
  });

  it("summarizes allocation lines as cost center and share", () => {
    const lines = summarizeFinancePayload("finance.cost_allocation", {
      lines: [
        { cost_center: "CC-100", organization_id: "o", department_id: "d1", basis_points: "6000" },
        { cost_center: "CC-200", organization_id: "o", department_id: "d2", basis_points: "4000" },
      ],
    });
    expect(lines).toEqual(["CC-100: 60.00%", "CC-200: 40.00%"]);
  });

  it("never throws on malformed payloads and returns null for other kinds", () => {
    expect(summarizeFinancePayload("finance.budget_change", null)).toEqual([
      "The payload could not be read. Open the approval record for the raw values.",
    ]);
    expect(summarizeFinancePayload("finance.budget_change", { amount_minor: "12.5" })?.[0]).toMatch(/could not be read/);
    expect(summarizeFinancePayload("finance.cost_allocation", { lines: [{ cost_center: "X", basis_points: "99999" }] })).toEqual([
      "X: ?",
    ]);
    expect(summarizeFinancePayload("project.close", {})).toBeNull();
  });
});
