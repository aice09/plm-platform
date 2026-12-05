import type { ProjectAction, ProjectStatus } from "@/lib/api/types";

// UI hints mirroring project/domain/lifecycle.go. The API decides; these only explain
// what is available and why. Keep in sync with the transitions table.
export interface ActionMeta {
  label: string;
  from: ProjectStatus[];
  requiresReason: boolean;
  /** Governed actions cannot be applied through the lifecycle endpoint. */
  governed?: "proposal" | "change-request";
  /** Change-request kind used for governed actions. */
  kind?: string;
  /** Shown for hidden / lineage-only actions. */
  hidden?: boolean;
}

export const ACTION_META: Record<ProjectAction, ActionMeta> = {
  submit: { label: "Submit proposal", from: ["DRAFT"], requiresReason: false },
  withdraw: { label: "Withdraw", from: ["PROPOSED"], requiresReason: true },
  start_review: { label: "Start review", from: ["PROPOSED"], requiresReason: false },
  return: { label: "Return to draft", from: ["UNDER_REVIEW"], requiresReason: true },
  approve: { label: "Approve proposal", from: ["UNDER_REVIEW"], requiresReason: false, governed: "proposal" },
  reject: { label: "Reject proposal", from: ["UNDER_REVIEW"], requiresReason: true, governed: "proposal" },
  activate: { label: "Activate", from: ["APPROVED"], requiresReason: false },
  hold: { label: "Put on hold", from: ["ACTIVE"], requiresReason: true },
  resume: { label: "Resume", from: ["ON_HOLD"], requiresReason: false },
  suspend: { label: "Suspend", from: ["ACTIVE", "ON_HOLD"], requiresReason: true },
  reinstate: { label: "Reinstate", from: ["SUSPENDED"], requiresReason: true, governed: "change-request", kind: "project.reinstate" },
  start_closure: { label: "Start closure", from: ["ACTIVE", "ON_HOLD", "SUSPENDED"], requiresReason: true },
  abort_closure: { label: "Abort closure", from: ["CLOSING"], requiresReason: true },
  close: { label: "Close", from: ["CLOSING"], requiresReason: true, governed: "change-request", kind: "project.close" },
  reopen: { label: "Reopen", from: ["CLOSED"], requiresReason: true, governed: "change-request", kind: "project.reopen" },
  archive: { label: "Archive", from: ["CLOSED", "REJECTED", "CANCELLED"], requiresReason: false },
  cancel: {
    label: "Cancel project",
    from: ["DRAFT", "PROPOSED", "UNDER_REVIEW", "APPROVED", "ACTIVE", "ON_HOLD", "SUSPENDED"],
    requiresReason: true,
  },
  mark_split: { label: "Mark split", from: ["ACTIVE", "ON_HOLD", "SUSPENDED"], requiresReason: true, hidden: true },
  mark_merged: { label: "Mark merged", from: ["ACTIVE", "ON_HOLD", "SUSPENDED"], requiresReason: true, hidden: true },
  // A freeze has its own endpoint and form (governance panel), so it is never a lifecycle button.
  freeze: { label: "Freeze governance", from: [], requiresReason: true, hidden: true },
};

/** Actions a user could take from this status once the other preconditions hold. */
export function actionsFromStatus(status: ProjectStatus): ProjectAction[] {
  return (Object.keys(ACTION_META) as ProjectAction[]).filter(
    (a) => !ACTION_META[a].hidden && ACTION_META[a].from.includes(status),
  );
}
