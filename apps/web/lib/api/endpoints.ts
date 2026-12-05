import "server-only";
import { cache } from "react";
import { ApiError } from "@/lib/api/client";
import { plm } from "@/lib/api/server";
import type {
  OrganizationOwner,
  Approval,
  BudgetView,
  ClosureChecklist,
  CostAllocation,
  Department,
  DirectoryUser,
  DirectorySource,
  DirectoryListing,
  DirectorySyncRun,
  LineageGraph,
  Me,
  Membership,
  OperationsSummary,
  Organization,
  Page,
  PolicyView,
  ProjectState,
  ProjectView,
  Role,
  StateAtResponse,
  JournalEvent,
} from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";

// Read-only server-side loaders. Mutations live in the feature actions files.

// cache(): layout and page share one API call per request.
export const getMe = cache(() => plm<Me>("/v1/me"));

export const listProjects = (q: { q?: string; status?: string; cursor?: string; limit?: number }) =>
  plm<Page<ProjectState>>("/v1/projects", { query: q });

export const getProject = cache((ref: string) => plm<ProjectView>(`/v1/projects/${encodeURIComponent(ref)}`));

export const listMembers = async (ref: string, opts: { at?: string; includeEnded?: boolean } = {}) => {
  const page = await plm<{ items: Membership[] | null }>(`/v1/projects/${encodeURIComponent(ref)}/members`, {
    query: { at: opts.at, include_ended: opts.includeEnded ? "true" : undefined },
  });
  return orEmpty(page.items);
};

export const listHistory = (ref: string, cursor?: string) =>
  plm<Page<JournalEvent>>(`/v1/projects/${encodeURIComponent(ref)}/history`, { query: { cursor } });

export const getStateAt = (ref: string, timestamp: string) =>
  plm<StateAtResponse>(`/v1/projects/${encodeURIComponent(ref)}/history/at`, { query: { timestamp } });

export const listApprovals = (q: { status?: string; project?: string; cursor?: string; limit?: number }) =>
  plm<Page<Approval>>("/v1/approvals", { query: q });

export const getProjectBudget = (ref: string) =>
  plm<BudgetView>(`/v1/projects/${encodeURIComponent(ref)}/budgets`);

export const listCostAllocations = async (ref: string, at?: string): Promise<CostAllocation[]> =>
  orEmpty(
    (await plm<{ items: CostAllocation[] | null }>(`/v1/projects/${encodeURIComponent(ref)}/cost-allocations`, {
      query: { at },
    })).items,
  );

export const getClosureChecklist = (ref: string) =>
  plm<ClosureChecklist>(`/v1/projects/${encodeURIComponent(ref)}/closure-checklist`);

export const getProjectLineage = (ref: string, depth: number) =>
  plm<LineageGraph>(`/v1/projects/${encodeURIComponent(ref)}/lineage`, { query: { depth } });

export const listApprovalPolicies = async (): Promise<PolicyView[]> =>
  orEmpty((await plm<{ items: PolicyView[] | null }>("/v1/admin/approval-policies")).items);

export const getRoles = async (): Promise<Role[]> => {
  // The API returns a map keyed by role key.
  const map = await plm<Record<string, Role>>("/v1/roles");
  return Object.values(map).sort((a, b) => a.name.localeCompare(b.name));
};

export const listOrganizations = async (): Promise<Organization[]> =>
  orEmpty((await plm<{ items: Organization[] | null }>("/v1/directory/organizations")).items);

/** The recorded owner, or null when the API answers 404 (no owner). Other failures still throw. */
export const getOrganizationOwner = async (orgId: string): Promise<OrganizationOwner | null> => {
  try {
    return await plm<OrganizationOwner>(`/v1/admin/organizations/${encodeURIComponent(orgId)}/owner`);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
};

export const listDepartments = async (orgId: string): Promise<Department[]> =>
  orEmpty(
    (await plm<{ items: Department[] | null }>(`/v1/directory/organizations/${encodeURIComponent(orgId)}/departments`))
      .items,
  );

/** One directory user by Talaan ID; null when the directory does not know the ID (404). */
export const getDirectoryUser = async (id: string): Promise<DirectoryUser | null> => {
  try {
    return await plm<DirectoryUser>(`/v1/directory/users/${encodeURIComponent(id)}`);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
};

export const getOperations = () => plm<OperationsSummary>("/v1/admin/operations");

/** Searches the directory; organizationId keeps only that organization's users, before the 20-result cap. */
export const searchUsers = async (q: string, organizationId?: string): Promise<DirectoryUser[]> =>
  orEmpty(
    (await plm<{ items: DirectoryUser[] | null }>("/v1/directory/users", {
      query: { q, organization_id: organizationId },
    })).items,
  );

/** The latest directory sync runs, newest first (administrators and auditors). */
export const listDirectorySyncRuns = async (): Promise<DirectorySyncRun[]> =>
  orEmpty((await plm<{ items: DirectorySyncRun[] | null }>("/v1/admin/directory/sync-runs")).items);

/** Every directory organization, active or not (ORG-5). Administrators and auditors. */
export const listLocalOrganizations = () => plm<DirectoryListing<Organization>>("/v1/admin/directory/organizations");

/** Every directory department, active or not (ORG-5). */
export const listLocalDepartments = () => plm<DirectoryListing<Department>>("/v1/admin/directory/departments");

/** Every directory user, active or not (ORG-5). Not a search: no name filter, no 20-result cap. */
export const listLocalUsers = () => plm<DirectoryListing<DirectoryUser>>("/v1/admin/directory/users");

/** The stored directory source, or null when none is stored (the API answers 404). Other failures still throw. */
export const getDirectorySource = async (): Promise<DirectorySource | null> => {
  try {
    return await plm<DirectorySource>("/v1/admin/directory/source");
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
};

/** Pending budget and cost allocation approvals for one project (at most one pending per kind). */
export const listPendingFinanceApprovals = async (ref: string): Promise<Approval[]> =>
  orEmpty((await listApprovals({ project: ref, status: "PENDING", limit: 50 })).items).filter(
    (a) => a.kind === "finance.budget_change" || a.kind === "finance.cost_allocation",
  );
