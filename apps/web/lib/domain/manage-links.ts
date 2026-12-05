// Project Manage menu and freeze gate, derived from the API's permissions and allowed_actions.
// Display rules only: the API checks every request. Pure functions, so they are unit tested.
import type { Permission, ProjectAction } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";

export interface ManageLink {
  href: string;
  label: string;
}

/** A freeze is offered exactly when the API lists it in allowed_actions. */
export function canFreezeProject(allowedActions: ProjectAction[] | null | undefined): boolean {
  return orEmpty(allowedActions).includes("freeze");
}

/**
 * The owner and manager links of one project. The freeze gate is allowed_actions, not
 * project.lifecycle: a freeze needs an approver or platform admin, which the API decides.
 */
export function projectManageLinks(
  ref: string,
  permissions: Permission[] | null | undefined,
  allowedActions: ProjectAction[] | null | undefined,
): ManageLink[] {
  const perms = new Set(orEmpty(permissions));
  const actions = orEmpty(allowedActions);
  const freeze = canFreezeProject(actions);
  const links: ManageLink[] = [];
  if (perms.has("project.lifecycle") && actions.some((a) => a !== "freeze")) {
    links.push({ href: `/projects/${ref}#lifecycle`, label: "Lifecycle actions" });
  }
  if (perms.has("governance.request")) {
    links.push({ href: `/projects/${ref}/governance`, label: "Governance requests" });
  } else if (freeze) {
    links.push({ href: `/projects/${ref}/governance`, label: "Freeze governance" });
  }
  if (perms.has("finance.request")) links.push({ href: `/projects/${ref}#finance`, label: "Budget and cost allocation" });
  if (perms.has("members.manage")) links.push({ href: `/projects/${ref}/members`, label: "Members" });
  return links;
}
