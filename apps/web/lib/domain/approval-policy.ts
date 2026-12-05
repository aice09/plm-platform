import type { ApprovalStep, PolicyView } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";

/** "plm-approver (quorum 1), then plm-security (quorum 2)". Steps are decided in order. */
export function describePolicySteps(steps: ApprovalStep[] | null): string {
  const list = orEmpty(steps);
  if (list.length === 0) return "No steps";
  return list.map((s) => `${s.role} (quorum ${s.quorum})`).join(", then ");
}

export function policySource(policy: Pick<PolicyView, "default">): string {
  return policy.default ? "Default (no stored policy)" : "Stored policy";
}
