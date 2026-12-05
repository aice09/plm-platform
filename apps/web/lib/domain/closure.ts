import type { ChecklistItem, ClosureChecklist } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";
import { statusLabel } from "@/lib/format";

// Labels for the closure checklist (spec 13.1). Unknown keys fall back to a readable form.
// Keyed by string on purpose: the API may add keys before this map does.
export const CHECKLIST_KEY_LABELS: Record<string, string> = {
  deliverables: "Deliverables and acceptance",
  commitments: "Outstanding commitments",
  resources: "Resources",
  access_and_grants: "Access and external grants",
  pending_approvals: "Pending approvals",
  retention_legal_hold: "Retention and legal hold",
  backup_snapshot: "Backup and snapshot",
  contractual_obligations: "Contractual obligations",
};

export type StatusVariant = "secondary" | "destructive" | "outline";

// Every status has a text label; colour is only the secondary cue.
const STATUS: Record<string, { label: string; variant: StatusVariant }> = {
  pass: { label: "Pass", variant: "secondary" },
  fail: { label: "Fail", variant: "destructive" },
  not_checked: { label: "Not checked", variant: "outline" },
  manual: { label: "Manual", variant: "outline" },
};

// Own properties only, so a key such as "constructor" never matches a prototype member.
function own<T>(map: Record<string, T>, key: string): T | undefined {
  return Object.hasOwn(map, key) ? map[key] : undefined;
}

export function checklistStatusLabel(status: string): string {
  return own(STATUS, status)?.label ?? statusLabel(status);
}

export function checklistStatusVariant(status: string): StatusVariant {
  return own(STATUS, status)?.variant ?? "outline";
}

export function checklistKeyLabel(key: string): string {
  return own(CHECKLIST_KEY_LABELS, key) ?? statusLabel(key);
}

/** The items whose failure refuses a close. Not_checked and manual never refuse. */
export function blockingFailures(checklist: ClosureChecklist): ChecklistItem[] {
  return orEmpty(checklist.items).filter((i) => i.blocking && i.status === "fail");
}
