// Hand-written models for the PLM Go REST API. Field names follow the Go JSON tags.
// Source: services/api/internal/** (domain structs and handlers.go). Keep in sync until
// an OpenAPI-generated client replaces this file.
//
// Known contract quirks (see the report):
// - Go nil slices serialize as null, so list-valued fields may be null when empty.
//   Read them through `orEmpty()`.

export type ExternalRef = string;
/** kernel.ID (UUID). */
export type ID = string;

export function orEmpty<T>(v: T[] | null | undefined): T[] {
  return v ?? [];
}

export type Classification = "PUBLIC" | "INTERNAL" | "CONFIDENTIAL" | "RESTRICTED";

export type ProjectStatus =
  | "DRAFT"
  | "PROPOSED"
  | "UNDER_REVIEW"
  | "APPROVED"
  | "ACTIVE"
  | "ON_HOLD"
  | "SUSPENDED"
  | "CLOSING"
  | "CLOSED"
  | "ARCHIVED"
  | "REJECTED"
  | "CANCELLED"
  | "SPLIT"
  | "MERGED";

/** Lifecycle actions accepted by POST /v1/projects/{ref}/{action} (ParseAction). */
export type ProjectAction =
  | "submit"
  | "withdraw"
  | "start_review"
  | "return"
  | "approve"
  | "reject"
  | "activate"
  | "hold"
  | "resume"
  | "suspend"
  | "reinstate"
  | "start_closure"
  | "abort_closure"
  | "close"
  | "reopen"
  | "archive"
  | "cancel"
  | "mark_split"
  | "mark_merged"
  // Listed in allowed_actions for callers who may freeze; it has its own endpoint, not the lifecycle one.
  | "freeze";

export type Responsibility = "sponsor" | "manager" | "technical_lead";

/** authz.Permission values returned in View.permissions. */
export type Permission =
  | "project.read"
  | "project.update"
  | "project.lifecycle"
  | "members.read"
  | "members.manage"
  | "departments.manage"
  | "history.read"
  | "history.export"
  | "finance.read"
  | "finance.request"
  | "resources.read"
  | "resources.request"
  | "governance.request";

export interface Origin {
  initiator_id: ExternalRef;
  initiator_org_id: ExternalRef;
  initiator_department_id: ExternalRef;
  sponsor_id: ExternalRef;
  original_owner_org_id: ExternalRef;
  original_primary_department_id: ExternalRef;
  original_manager_id?: ExternalRef;
  proposal_ref?: string;
  objective: string;
  justification: string;
  initial_classification: Classification;
  original_budget_minor?: number;
  budget_currency?: string;
  source_system?: string;
  source_request_id?: string;
  initiated_at: string;
  approved_at?: string;
  approval_ref?: string;
}

/** project/domain State (also the history snapshot). */
export interface ProjectState {
  id: ID;
  code: string;
  name: string;
  description: string;
  objective: string;
  type: string;
  classification: Classification;
  status: ProjectStatus;
  owner_organization_id: ExternalRef;
  primary_department_id: ExternalRef;
  sponsor_id: ExternalRef;
  manager_id?: ExternalRef;
  technical_lead_id?: ExternalRef;
  governance_frozen: boolean;
  freeze_reason?: string;
  origin: Origin;
  version: number;
  created_at: string;
  updated_at: string;
  activated_at?: string;
  closed_at?: string;
}

/** project/application View: State plus what the caller may do. Flattened in JSON. */
export interface ProjectView extends ProjectState {
  allowed_actions: ProjectAction[] | null;
  permissions: Permission[] | null;
}

export type MembershipStatus = "ACTIVE" | "REMOVED" | "EXPIRED";

export interface Membership {
  id: ID;
  project_id: ID;
  user_id: ExternalRef;
  role: string;
  relationship: string;
  status: MembershipStatus;
  valid_from: string;
  valid_until?: string;
  added_by: ExternalRef;
  sponsor_id?: ExternalRef;
  justification?: string;
  approval_ref?: string;
  removed_at?: string;
  removed_by?: ExternalRef;
  removal_reason?: string;
  version: number;
  created_at: string;
}

export interface Role {
  key: string;
  name: string;
  permissions: string[] | null;
  external_allowed: boolean;
  system: boolean;
}

export type ApprovalKind =
  | "project.approval"
  | "project.reinstate"
  | "project.close"
  | "project.reopen"
  | "project.primary_department"
  | "project.classification"
  | "project.unfreeze"
  | "membership.external_access"
  | "finance.budget_change"
  | "finance.cost_allocation"
  | "participation.cross_org"
  | "project.split"
  | "project.merge"
  | "project.spin_off";

export type ApprovalStatus = "PENDING" | "APPROVED" | "REJECTED" | "CANCELLED" | "EXECUTED";

/** governance/domain Approval. */
export interface Approval {
  id: ID;
  project_id: ID;
  kind: ApprovalKind;
  status: ApprovalStatus;
  payload: Record<string, unknown> | null;
  reason: string;
  required_role: string;
  requested_by: ExternalRef;
  requested_at: string;
  decided_by?: ExternalRef;
  decided_at?: string;
  decision_reason?: string;
  executed_at?: string;
  version: number;
}

/** kernel.Actor (json tags are snake_case). */
export interface Actor {
  user_id?: ExternalRef;
  org_id?: ExternalRef;
  department_id?: ExternalRef;
  service?: string;
}

/** Journal event (openapi.yaml Event). Optional strings are omitted when empty. */
export interface JournalEvent {
  id: ID;
  aggregate_type: string;
  aggregate_id: ID;
  project_id: ID;
  type: string;
  schema_version: number;
  actor: Actor;
  occurred_at: string;
  effective_at: string;
  reason?: string;
  approval_ref?: string;
  correlation_id?: string;
  causation_id?: string;
  correction_of?: ID | null;
  /** Event-specific data (before/after values for changes). */
  payload: unknown;
}

export interface Page<T> {
  items: T[] | null;
  next_cursor?: string;
}

export interface Me {
  user_id: ExternalRef;
  username: string;
  relationship: "INTERNAL" | "EXTERNAL" | "RESEARCHER" | string;
  organization_id: ExternalRef;
  department_id: ExternalRef;
  active: boolean;
  platform_roles: string[] | null;
}

export interface Organization {
  id: ExternalRef;
  name: string;
  active: boolean;
}

export interface Department {
  id: ExternalRef;
  organization_id: ExternalRef;
  name: string;
  active: boolean;
}

export interface DirectoryUser {
  id: ExternalRef;
  username: string;
  display_name: string;
  organization_id?: ExternalRef;
  department_id?: ExternalRef;
  relationship: string;
  active: boolean;
}

/** A list of every directory row, active or not (ORG-5). truncated is set when the API cut the list short. */
export interface DirectoryListing<T> {
  items: T[];
  truncated: boolean;
}

/** AddResult: 201 with membership, or 202 with approval. */
export interface AddMemberResult {
  membership?: Membership;
  approval?: Approval;
}

/** GET /v1/projects/{ref}/history/at response. */
export interface StateAtResponse {
  timestamp: string;
  project: ProjectState;
  members: Membership[] | null;
}

/** finance/domain BudgetVersion. amount_minor is an int64 in minor units (never a float). */
export interface BudgetVersion {
  budget_id: ID;
  version_no: number;
  kind: "ORIGINAL" | "REVISED";
  amount_minor: number;
  currency: string;
  effective_from: string;
  approval_ref: ID;
  reason: string;
  impact_assessment: string;
  created_at: string;
}

/** GET /v1/projects/{ref}/budgets. current and currency are absent when the project has no budget. */
export interface BudgetView {
  project_id: ID;
  as_of: string;
  budget_id?: ID;
  currency?: string;
  current?: BudgetVersion;
  versions: BudgetVersion[] | null;
}

/** One allocation line; basis_points is 1 to 10000 (10000 = 100%). */
export interface CostAllocation {
  plan_id: ID;
  cost_center: string;
  organization_id: ID;
  department_id: ID;
  basis_points: number;
  valid_from: string;
  valid_until?: string;
  approval_ref: ID;
  set_by: ExternalRef;
  reason: string;
}

/** GET /v1/projects/{ref}/closure-checklist. Evaluated on read; nothing is stored. */
export type ChecklistStatus = "pass" | "fail" | "not_checked" | "manual";

export type ChecklistKey =
  | "deliverables"
  | "commitments"
  | "resources"
  | "access_and_grants"
  | "pending_approvals"
  | "retention_legal_hold"
  | "backup_snapshot"
  | "contractual_obligations";

export interface ChecklistItem {
  key: ChecklistKey;
  source: string;
  blocking: boolean;
  status: ChecklistStatus;
  reason: string;
}

export interface ClosureChecklist {
  project_id: ID;
  code: string;
  status: ProjectStatus;
  closable: boolean;
  blocking: string[] | null;
  items: ChecklistItem[] | null;
}

export type LineageRelation = "SPLIT_FROM" | "MERGED_INTO" | "SPUN_OFF_FROM";

export interface LineageNode {
  id: ID;
  code: string;
  name: string;
  /** Project status as a string; not guaranteed to be a known ProjectStatus. */
  status: string;
  direction: "root" | "ancestor" | "descendant";
  depth: number;
}

/** ancestor_id is the source, predecessor or parent; descendant_id is the child or survivor. */
export interface LineageLink {
  relation: LineageRelation;
  ancestor_id: ID;
  descendant_id: ID;
  approval_id: ID;
  recorded_at: string;
}

/** GET /v1/projects/{ref}/lineage. */
export interface LineageGraph {
  project_id: ID;
  depth: number;
  nodes: LineageNode[] | null;
  links: LineageLink[] | null;
}

export interface ApprovalStep {
  role: string;
  quorum: number;
}

/** GET /v1/admin/approval-policies (one per approval kind). */
export interface PolicyView {
  kind: ApprovalKind;
  steps: ApprovalStep[] | null;
  /** True when no policy is stored and the single-step default applies. */
  default: boolean;
}

export interface ApiErrorBody {
  error: { code: string; message: string; correlation_id: string };
}

export const PLATFORM_ROLE_APPROVER = "plm-approver";
export const PLATFORM_ROLE_AUDITOR = "plm-auditor";
export const PLATFORM_ROLE_ADMIN = "plm-admin";
export const PLATFORM_ROLE_SECURITY = "plm-security";

/** GET /v1/admin/organizations/{org_id}/owner. */
/** GET /v1/admin/operations: counts only (ADR-0022). */
/** The last successful directory sync and the latest finished run (codes only). */
export interface DirectorySync {
  last_succeeded_at: string | null;
  last_status: string;
  last_error_code: string;
  age_seconds: number | null;
}

export interface OperationsSummary {
  version: string;
  commit: string;
  outbox: { pending: number; failed: number; oldest_pending_age_seconds: number };
  rms_dispatch: { pending: number; failed: number };
  directory_drift: { open: number };
  directory_sync: DirectorySync;
  sharing_notices_owed: number;
  generated_at: string;
}

/** One directory sync run from GET /v1/admin/directory/sync-runs. error_code is a code, never raw text. */
export interface DirectorySyncRun {
  id: string;
  started_at: string;
  finished_at?: string;
  status: "REQUESTED" | "RUNNING" | "SUCCEEDED" | "FAILED";
  error_code?: string;
  added: number;
  updated: number;
  deactivated: number;
}

/** The stored directory source (ADR-0021). The password is never sent: only whether one is stored. */
export interface DirectorySource {
  mode: "ldap" | "local";
  url: string;
  bind_dn: string;
  base_dn: string;
  ca_pem: string;
  password_set: boolean;
  updated_at: string;
}

export interface OrganizationOwner {
  organization_id: string;
  user_id: string;
  set_by: { user_id?: string; org_id?: string; department_id?: string };
  set_at: string;
  reason: string;
}
