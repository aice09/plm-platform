// Navigation and page gates derived from GET /v1/me platform_roles. These only decide what to
// show; the API enforces every rule on each call. Pure functions, so they are unit tested.
import {
  orEmpty,
  PLATFORM_ROLE_ADMIN,
  PLATFORM_ROLE_APPROVER,
  PLATFORM_ROLE_AUDITOR,
  PLATFORM_ROLE_SECURITY,
} from "@/lib/api/types";

/** Roles that may appear as an approval step (see ApprovalStep in openapi.yaml). */
export const DECISION_ROLES = [PLATFORM_ROLE_APPROVER, PLATFORM_ROLE_SECURITY] as const;

export function hasPlatformRole(roles: string[] | null | undefined, role: string): boolean {
  return orEmpty(roles).includes(role);
}

export function isPlatformAdmin(roles: string[] | null | undefined): boolean {
  return hasPlatformRole(roles, PLATFORM_ROLE_ADMIN);
}

/** Approvers and security staff see the approval queue and may decide (the API checks the step role). */
export function canDecideApprovals(roles: string[] | null | undefined): boolean {
  return DECISION_ROLES.some((r) => hasPlatformRole(roles, r));
}

/** The Operations page: platform administrators and auditors (GET /v1/admin/operations). */
export function canViewOperations(roles: string[] | null | undefined): boolean {
  return isPlatformAdmin(roles) || hasPlatformRole(roles, PLATFORM_ROLE_AUDITOR);
}

export interface NavLink {
  href: string;
  label: string;
}

export interface NavSection {
  title: string;
  links: NavLink[];
}

/** Sidebar sections for the caller. A link appears once even when several roles grant it. */
export function navSections(roles: string[] | null | undefined): NavSection[] {
  const sections: NavSection[] = [
    {
      title: "Workspace",
      links: [
        { href: "/", label: "Dashboard" },
        { href: "/projects", label: "Projects" },
      ],
    },
  ];
  if (canDecideApprovals(roles)) sections.push({ title: "Decisions", links: [{ href: "/approvals", label: "Approvals" }] });
  if (hasPlatformRole(roles, PLATFORM_ROLE_AUDITOR)) {
    // The approvals list with every status: a read-only history for auditors.
    sections.push({ title: "Audit", links: [{ href: "/approvals?status=", label: "Approval history" }] });
  }
  if (canViewOperations(roles)) sections.push({ title: "Operations", links: [{ href: "/admin/operations", label: "Operations" }] });
  if (isPlatformAdmin(roles)) sections.push({ title: "Administration", links: [{ href: "/admin", label: "Administration" }] });
  return sections;
}
