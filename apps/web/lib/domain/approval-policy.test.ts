import { describe, expect, it } from "vitest";
import { describePolicySteps, policySource } from "@/lib/domain/approval-policy";

describe("approval policy display", () => {
  it("describes steps in order with their quorum", () => {
    expect(
      describePolicySteps([
        { role: "plm-approver", quorum: 1 },
        { role: "plm-security", quorum: 2 },
      ]),
    ).toBe("plm-approver (quorum 1), then plm-security (quorum 2)");
  });

  it("handles null and empty steps", () => {
    expect(describePolicySteps(null)).toBe("No steps");
    expect(describePolicySteps([])).toBe("No steps");
  });

  it("says whether the policy is the default or stored", () => {
    expect(policySource({ default: true })).toBe("Default (no stored policy)");
    expect(policySource({ default: false })).toBe("Stored policy");
  });
});
