"use server";

import { runAction, type ActionResult } from "@/lib/api/action";
import { plm } from "@/lib/api/server";
import type {
  AddMemberResult,
  Approval,
  ApprovalKind,
  DirectoryUser,
  Membership,
  ProjectAction,
  Department,
  ProjectView,
} from "@/lib/api/types";

// All mutations go through the API, which enforces authorization and approvals. Results
// are returned (not thrown) so the UI shows the API message and correlation id.

// encodeURIComponent leaves "." and ".." alone, and fetch would resolve them: refuse them.
const enc = (segment: string): string => {
  if (segment === "" || segment === "." || segment === "..") throw new Error("invalid path segment");
  return encodeURIComponent(segment);
};

export async function lifecycleAction(
  ref: string,
  version: number,
  action: ProjectAction,
  reason?: string,
): Promise<ActionResult<ProjectView>> {
  return runAction(() =>
    plm<ProjectView>(`/v1/projects/${enc(ref)}/${enc(action)}`, {
      method: "POST",
      ifMatch: version,
      // Omit the body when there is no reason: the API reads an empty body as "no reason".
      body: reason ? { reason } : undefined,
    }),
  );
}

/** approve / reject of the pending proposal approval (the project-level decision). */
export async function decideProposalAction(
  ref: string,
  version: number,
  decision: "approve" | "reject",
  reason?: string,
): Promise<ActionResult<ProjectView>> {
  return runAction(() =>
    plm<ProjectView>(`/v1/projects/${enc(ref)}/${enc(decision)}`, {
      method: "POST",
      ifMatch: version,
      body: reason ? { reason } : undefined,
    }),
  );
}

export async function requestChangeAction(
  ref: string,
  kind: ApprovalKind,
  payload: Record<string, unknown>,
  reason?: string,
): Promise<ActionResult<Approval>> {
  return runAction(() =>
    plm<Approval>(`/v1/projects/${enc(ref)}/change-requests`, {
      method: "POST",
      body: { kind, payload, reason: reason ?? "" },
    }),
  );
}

export async function freezeAction(ref: string, version: number, reason: string): Promise<ActionResult<ProjectView>> {
  return runAction(() =>
    plm<ProjectView>(`/v1/projects/${enc(ref)}/freeze`, { method: "POST", ifMatch: version, body: { reason } }),
  );
}

export interface AddMemberInput {
  projectRef: string;
  userId: string;
  role: string;
  validFrom?: string;
  validUntil?: string;
  sponsorId?: string;
  justification?: string;
  reason?: string;
}

export async function addMemberAction(input: AddMemberInput): Promise<ActionResult<AddMemberResult>> {
  return runAction(() =>
    plm<AddMemberResult>(`/v1/projects/${enc(input.projectRef)}/members`, {
      method: "POST",
      body: {
        user_id: input.userId,
        role: input.role,
        valid_from: input.validFrom,
        valid_until: input.validUntil,
        sponsor_id: input.sponsorId,
        justification: input.justification,
        reason: input.reason,
      },
    }),
  );
}

/** If-Match is the membership's own version (its `version` field), not the project's. */
export async function removeMemberAction(
  projectRef: string,
  membershipId: string,
  version: number,
  reason: string,
): Promise<ActionResult<Membership[]>> {
  // The API reads the removal reason from the query string on DELETE.
  return runAction(() =>
    plm<Membership[]>(`/v1/projects/${enc(projectRef)}/members/${enc(membershipId)}`, {
      method: "DELETE",
      ifMatch: version,
      query: { reason },
    }),
  );
}

/** If-Match is the approval's own version (its `version` field), not the project's. */
export async function decideApprovalAction(
  id: string,
  version: number,
  decision: "approve" | "reject",
  reason?: string,
): Promise<ActionResult<Approval>> {
  return runAction(() =>
    plm<Approval>(`/v1/approvals/${enc(id)}/decision`, {
      method: "POST",
      ifMatch: version,
      body: { decision, reason: reason ?? "" },
    }),
  );
}

/** Searches the directory. With organizationId, the API matches only that organization's users (before its limit). */
export async function searchDirectoryAction(q: string, organizationId?: string): Promise<ActionResult<DirectoryUser[]>> {
  return runAction(async () => {
    const page = await plm<{ items: DirectoryUser[] | null }>("/v1/directory/users", {
      query: { q, organization_id: organizationId },
    });
    return page.items ?? [];
  });
}

export interface CreateProjectInput {
  code?: string;
  name: string;
  description?: string;
  objective?: string;
  justification?: string;
  type?: string;
  classification: string;
  ownerOrganizationId: string;
  primaryDepartmentId: string;
  sponsorId: string;
  managerId?: string;
  technicalLeadId?: string;
  proposalRef?: string;
  originalBudgetMinor?: number;
  budgetCurrency?: string;
}

export async function createProjectAction(input: CreateProjectInput): Promise<ActionResult<ProjectView>> {
  return runAction(() =>
    plm<ProjectView>("/v1/projects", {
      method: "POST",
      body: {
        code: input.code,
        name: input.name,
        description: input.description,
        objective: input.objective,
        justification: input.justification,
        type: input.type,
        classification: input.classification,
        owner_organization_id: input.ownerOrganizationId,
        primary_department_id: input.primaryDepartmentId,
        sponsor_id: input.sponsorId,
        manager_id: input.managerId,
        technical_lead_id: input.technicalLeadId,
        proposal_ref: input.proposalRef,
        original_budget_minor: input.originalBudgetMinor,
        budget_currency: input.budgetCurrency,
      },
    }),
  );
}

export async function listDepartmentsAction(orgId: string): Promise<ActionResult<Department[]>> {
  return runAction(async () => {
    const page = await plm<{ items: Department[] | null }>(
      `/v1/directory/organizations/${enc(orgId)}/departments`,
    );
    return page.items ?? [];
  });
}

export interface BudgetChangeInput {
  /** Minor units as a JSON number; the form refuses values above Number.MAX_SAFE_INTEGER. */
  amountMinor: number;
  currency: string;
  baseVersion: number;
  impactAssessment: string;
  reason: string;
}

/** 202 with the pending approval. The budget changes only when an approver approves it. */
export async function requestBudgetChangeAction(
  ref: string,
  input: BudgetChangeInput,
  idempotencyKey: string,
): Promise<ActionResult<Approval>> {
  return runAction(() =>
    plm<Approval>(`/v1/projects/${enc(ref)}/budget-change-requests`, {
      method: "POST",
      idempotencyKey,
      body: {
        amount_minor: input.amountMinor,
        currency: input.currency,
        base_version: input.baseVersion,
        impact_assessment: input.impactAssessment,
        reason: input.reason,
      },
    }),
  );
}

export interface CostAllocationLineInput {
  costCenter: string;
  departmentId: string;
  basisPoints: number;
}

/** 202 with the pending approval. The new plan replaces the current one only when approved. */
export async function requestCostAllocationAction(
  ref: string,
  lines: CostAllocationLineInput[],
  reason: string,
  idempotencyKey: string,
): Promise<ActionResult<Approval>> {
  return runAction(() =>
    plm<Approval>(`/v1/projects/${enc(ref)}/cost-allocation-requests`, {
      method: "POST",
      idempotencyKey,
      body: {
        lines: lines.map((l) => ({
          cost_center: l.costCenter,
          department_id: l.departmentId,
          basis_points: l.basisPoints,
        })),
        reason,
      },
    }),
  );
}
