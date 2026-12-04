import { actionsFromStatus, ACTION_META } from "@/lib/domain/lifecycle";
import type { ProjectView } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";

export interface Unavailable {
  action: string;
  label: string;
  reason: string;
}

/**
 * Explains why lifecycle actions are not offered. The API decides what is allowed; this
 * only turns allowed_actions, permissions and status into readable reasons.
 */
export function explainUnavailable(view: ProjectView): Unavailable[] {
  const allowed = new Set(orEmpty(view.allowed_actions));
  const perms = new Set(orEmpty(view.permissions));
  const out: Unavailable[] = [];

  if (!perms.has("project.lifecycle")) {
    out.push({
      action: "*",
      label: "Lifecycle changes",
      reason: "Your role on this project does not include lifecycle changes.",
    });
    return out;
  }
  if (view.governance_frozen) {
    out.push({
      action: "*",
      label: "Lifecycle changes",
      reason: `Governance is frozen${view.freeze_reason ? `: ${view.freeze_reason}` : ""}. Changes may be blocked until it is lifted.`,
    });
  }
  for (const action of actionsFromStatus(view.status)) {
    if (allowed.has(action)) continue;
    const meta = ACTION_META[action];
    const reason = meta.governed
      ? `Requires a governance decision (${meta.governed === "proposal" ? "proposal approval" : "change request"}).`
      : `Not allowed while the project is ${view.status.replaceAll("_", " ").toLowerCase()}.`;
    out.push({ action, label: meta.label, reason });
  }
  return out;
}
