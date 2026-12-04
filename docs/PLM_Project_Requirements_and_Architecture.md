# Enterprise Project Lifecycle Management (PLM)
## Product Requirements, Architecture, Workflows, Data Model, and Delivery Plan

**Document status:** Baseline project specification  
**Purpose:** Authoritative implementation brief for Claude Code and the engineering team  
**Scope:** Enterprise Project Lifecycle Management (PLM) platform and its integrations  
**Primary rule:** PLM owns project identity, lifecycle, ownership, membership, governance, provenance, and project-level financial context. It does not own organizational identity, authentication, infrastructure resource provisioning, or storage execution.

---

# 1. Executive Summary

Build an enterprise-grade Project Lifecycle Management (PLM) platform that governs projects from proposal and initiation through approval, execution, organizational participation, resource allocation, transfer, suspension, closure, archival, and historical review.

The platform must maintain a reliable record of:

- Who initiated a project, why it was initiated, who sponsored it, and who originally owned it.
- Which organization owns the project now and which department is its primary department.
- Which departments participate, and during what effective periods.
- Who is responsible for the project and which users have project-specific roles.
- Which budgets, cost allocations, resource requests, and commitments are associated with the project.
- What approvals were required and obtained for material changes.
- How ownership, membership, funding, classification, and project state changed over time.
- Which resources were transferred, retained, shared, or decommissioned during a project transfer or closure.
- How the project relates to predecessor, successor, split, merged, or spun-off projects.

PLM must preserve history. It must not destructively overwrite important business facts or erase project provenance. Current state is a projection of approved changes and recorded events. Corrections should be recorded through correction or reversal events rather than silently rewriting historical facts.

PLM integrates with:
- **Talaan:** authoritative organizational identity, people, organizations, departments, and organizational history.
- **Keycloak:** authentication, SSO, MFA, OIDC/OAuth2/SAML, token issuance.
- **RMS (Resource Management System):** resource requests, quotas, allocations, provisioning workflows, usage and resource lifecycle.
- **Data Sharing:** governed internal and external data/resource sharing grants.
- **Data Storage:** storage operations and storage-provider integrations.
- **MLP:** machine-learning platform consuming approved projects, datasets, and resources.

PLM must remain independently deployable and must not become a monolith that owns the responsibilities of these systems.

---

# 2. Product Vision and Goals

## 2.1 Vision

Provide a trusted enterprise system of record for project identity, accountability, lifecycle, ownership, governance, and history across organizations and departments.

## 2.2 Primary goals

1. Establish one authoritative record for every project.
2. Preserve project origin and provenance permanently.
3. Support one current owning organization and one primary department per project, with multiple participating departments.
4. Support many project members, each with an explicit project role and effective membership period.
5. Make ownership and responsibility changes controlled, reviewable workflows.
6. Separate project ownership from resource ownership and resource access.
7. Track project budgets, cost allocations, commitments, actuals, and forecasts without confusing financial budgets with capacity quotas.
8. Integrate with RMS without provisioning infrastructure directly from PLM.
9. Support internal employees, cross-organization collaborators, researchers, and external users under explicit governance.
10. Provide complete auditability and point-in-time historical reconstruction.
11. Support project lineage, including split, merge, spin-off, and successor relationships.
12. Provide APIs and event contracts for the wider enterprise platform.
13. Make workflows durable, idempotent, recoverable, and observable.
14. Deliver a secure, scalable, maintainable application suitable for production.

## 2.3 Non-goals

PLM is not:
- The authoritative employee or organization directory.
- An LDAP server or identity provider.
- The authentication or SSO platform.
- A storage control plane or Ceph administration interface.
- A hypervisor, Kubernetes, GPU, or network provisioning engine.
- The authoritative engine for temporary sharing grants.
- A replacement for finance, procurement, legal, HR, or data catalog systems.

PLM may reference and integrate with these systems, but must not duplicate their authority.

---

# 3. System Context and Ownership Boundaries

## 3.1 Enterprise system responsibilities

| System | Authoritative responsibility | PLM interaction |
|---|---|---|
| Talaan | People, organizational identity, organizations, departments, organizational hierarchy and history | Resolves stable user/org/department IDs and current organizational facts |
| Keycloak | Authentication, SSO, MFA, OIDC/OAuth2/SAML, sessions and tokens | PLM is an OIDC client and API resource server |
| PLM | Project identity, lifecycle, ownership, roles, membership, provenance, project governance, project history and project financial context | Owns project domain |
| RMS | Resource requests, allocations, quotas, resource lifecycle, provisioning orchestration, usage and resource cost attribution | Receives approved project-linked resource requests and returns allocation/usage state |
| Data Sharing | Sharing agreements, access grants, external sharing, grant expiry and revocation | Receives project context and ownership/approval decisions |
| Data Storage | Storage API and provider operations | Executes storage operations requested through RMS or authorized workflows |
| MLP | ML workloads, experiments, models, pipelines, workspaces and serving | Consumes project identity, authorized datasets and RMS allocations |

## 3.2 Critical ownership rules

- Talaan owns organization and department identity. PLM stores stable external IDs and only the display/cache data needed for reliable operation.
- Keycloak authenticates users. PLM does not store user passwords.
- Keycloak's `sub` is its own subject identifier. PLM must map it to a stable Talaan user UUID through a trusted claim or identity mapping.
- PLM owns project membership and project-specific roles.
- PLM does not assume that being in a department grants access to every project associated with that department.
- PLM does not assume that department participation automatically grants access to project resources.
- RMS owns resource allocations, quotas, resource lifecycle, and provisioning status.
- Data Sharing owns temporary sharing grants and their revocation execution.
- Data Storage executes storage operations; it must not expose Ceph administrator credentials to PLM.
- A project transfer does not automatically transfer every resource or grant.
- A project can exist without infrastructure resources.
- Organization-level resources may exist without a project where RMS policy permits them.

## 3.3 High-level architecture

```text
                         Employees / Researchers / External Users
                                           |
                                           v
                                  Keycloak (SSO / MFA)
                                           |
                                  OIDC access token
                                           |
                                           v
+----------------------+          +-----------------------------+
| Talaan               |<-------->| PLM Web Application         |
| LDAPv3 + Identity API|          | Next.js / TypeScript        |
| Organizations        |          +--------------+--------------+
| Departments          |                         |
| People / Groups      |                         v
| Identity history     |          +-----------------------------+
+----------------------+          | PLM API / Domain Services    |
                                  | Go / REST / OpenAPI          |
                                  +---+----------+----------+----+
                                      |          |          |
                                      v          v          v
                                  PostgreSQL  Workflow   Event Outbox
                                              Engine          |
                                                              v
                      +----------------+----------------+----------------+
                      |                |                |                |
                      v                v                v                v
                    RMS          Data Sharing      Audit/Events       MLP
              Resource control   Grants/expiry      consumers       Workloads
                      |
                      v
                 Data Storage
                      |
                      v
              Ceph / OpenStack / Kubernetes
```

The diagram is logical. Deploy services independently where operational needs justify it. Do not create unnecessary microservices in the first release.

---

# 4. Actors and Access Model

## 4.1 User relationship categories

The platform must support:
1. Internal employees.
2. External users belonging to another organization.
3. Researchers or collaborators who are not company employees.

These are identity relationship categories, not authorization decisions by themselves. Authorization must also consider project membership, role, sponsor, validity dates, classification, approval state, and policy.

## 4.2 Project roles

Provide configurable project roles, with sensible defaults:

- Project Sponsor
- Project Owner
- Project Manager
- Technical Lead
- Project Administrator
- Project Member / Contributor
- Finance Reviewer
- Security Reviewer
- Data Steward
- Auditor / Read-only Viewer
- External Collaborator

A person may hold different roles in different projects. A project role must not be confused with an organization-wide role.

## 4.3 Authorization model

Use RBAC plus ABAC:
- RBAC determines permitted actions for a project role.
- ABAC evaluates project state, organization, department, classification, user relationship, resource sensitivity, approval status, validity dates, and other contextual conditions.

Authorization must be enforced in the backend. Hiding UI controls is not security.

Suggested policy inputs:
- `subject.user_id`
- `subject.relationship_type`
- `subject.organization_id`
- `subject.department_id`
- `subject.active`
- `project.id`
- `project.status`
- `project.owner_organization_id`
- `project.primary_department_id`
- `project.classification`
- `membership.role`
- `membership.valid_from`
- `membership.valid_until`
- `action`
- `resource.type`
- `resource.classification`
- `grant.status`
- `approval.status`

OPA may be introduced if policy complexity warrants it. Keep policy evaluation behind an interface so the first implementation can use well-structured application policy code.

## 4.4 External collaborators

External access requires:
- A Talaan identity or a governed external identity reference.
- A named internal sponsor.
- A reason and business justification.
- An explicit project role.
- Start and expiry dates.
- Required confidentiality, legal, security, or data-sharing approvals.
- Explicit resource/data grants where required.

Project membership alone must not silently grant access to every storage resource or dataset.

---

# 5. Project Domain and Lifecycle

## 5.1 Project identity

Every project has:
- Immutable internal project UUID.
- Human-readable project code, unique and never reused.
- Name and description.
- Objective and business justification.
- Project type/category.
- Classification.
- Current status.
- Owning organization ID from Talaan.
- Primary department ID from Talaan.
- Sponsor, project owner, project manager, and technical lead references.
- Created/initiated/approved/effective timestamps.
- Version/concurrency metadata.

Never use mutable organization names, department names, LDAP DNs, or usernames as integration keys. Use immutable IDs.

## 5.2 Ownership model

A project has:
- Exactly one current owning organization.
- Exactly one current primary department.
- Zero or more participating departments.
- Zero or more members.
- Zero or more cost allocations.

A primary department should normally belong to the owning organization. If an exception is allowed, it must be explicit, validated, and approved.

A cross-functional project still has one accountable owner. Other departments participate through dated participation records and do not become co-owners by implication.

## 5.3 Lifecycle states

Implement an explicit state machine. Proposed states:

```text
DRAFT
  -> PROPOSED
  -> UNDER_REVIEW
  -> APPROVED
  -> ACTIVE
  -> ON_HOLD
  -> ACTIVE
  -> SUSPENDED
  -> ACTIVE (only after reapproval)
  -> CLOSING
  -> CLOSED
  -> ARCHIVED
```

Additional terminal or exceptional states may include:
- REJECTED
- CANCELLED
- SPLIT
- MERGED

Rules:
- State transitions must be validated by the domain layer.
- Every material transition records actor, timestamp, reason, and approval reference.
- Closed or archived projects are not deleted.
- Reopening requires approval and validation of ownership, funding, resources, access, and retention obligations.
- A project in dispute may have a governance freeze that blocks sensitive changes while allowing safe read access.
- A suspended project must have explicit rules for existing workloads, resources, access, costs, and retention.

## 5.4 Project initiation and provenance

Capture immutable origin facts:
- Initiator user ID.
- Initiator's organization and department at initiation time.
- Sponsor.
- Original owning organization.
- Original primary department.
- Original project manager, if assigned.
- Proposal or business-case reference.
- Objective and justification.
- Initiation date.
- Approval date and approval references.
- Original approved budget and currency.
- Initial classification.
- Source system/request ID where applicable.

Distinguish these roles:
- **Initiator:** person who submitted the original project request.
- **Sponsor:** person accountable for sponsorship or funding.
- **Original owner:** organization initially accountable.
- **Current owner:** organization currently accountable.
- **Project manager:** person managing delivery.
- **Technical lead:** person accountable for technical direction.
- **Approver:** person who approved a specific decision.
- **Contributor:** person participating in project work.

If the initiator leaves the company or changes departments, preserve the original initiator reference and historical organizational context. Reassign current responsibilities through a separate approved action.

---

# 6. Organization and Department Integration

PLM must not recreate the Talaan organization directory as a second source of truth.

PLM should maintain references such as:
- `talaan_organization_id`
- `talaan_department_id`
- `talaan_user_id`

Optional cached fields may include display name, code, status, and last synchronization timestamp. Cached values are not authoritative.

PLM must handle:
- Organization rename.
- Department rename.
- Department transfer to another organization.
- Department dissolution.
- Organization restructuring.
- User termination or deactivation.
- User department changes.
- Stale or temporarily unavailable Talaan data.

When a department is dissolved or transferred, PLM must not silently rewrite project ownership. Identify affected projects and start an impact review or governed migration process.

Talaan organization events should be consumed through an idempotent integration. Reconciliation must be available if events are missed.

---

# 7. Project Membership and Group Management

## 7.1 Membership

Membership records should include:
- Project ID.
- Stable Talaan user ID.
- Project role.
- Membership status.
- Added by.
- Start/effective date.
- Expiry date, where applicable.
- Removal date and reason.
- Approval reference, if required.
- External collaborator sponsor, if applicable.

A user may belong to multiple projects without changing their department in Talaan.

## 7.2 Logical project groups

Support logical project groups such as:
- `plm-<project-code>-owners`
- `plm-<project-code>-admins`
- `plm-<project-code>-developers`
- `plm-<project-code>-testers`
- `plm-<project-code>-viewers`
- `plm-<project-code>-external-collaborators`

These are PLM-managed logical groups. They do not have to be native Ceph groups or Keycloak groups.

Do not make Keycloak the authoritative project membership database. Keycloak may receive selected group/role projections when needed, but PLM remains authoritative for project membership. Do not put large or rapidly changing project permission sets in JWTs.

## 7.3 Expiry and revocation

PLM should record membership validity and emit events for downstream consumers. Data Sharing/RMS must enforce their own grant expiry and backend revocation. Keycloak tokens are not a substitute for immediate authorization checks; use short-lived tokens and resource-side checks for sensitive operations.

---

# 8. Departments, Participation, and Cost Allocation

A project may involve multiple departments:
- One primary department.
- Multiple participating departments.
- Effective start and end dates for each participation.
- Participation purpose or contribution description.
- Optional cost allocation and approval references.

Department joining or leaving a project is a governed, dated event. Leaving does not automatically delete work products, terminate all resource access, or transfer project ownership.

Cost allocation must support effective-dated percentages or amounts, cost center references, currency, and approval history. Historical expenses remain attributed to the cost center and period under which they were incurred, even after project ownership changes.

---

# 9. Finance and Budget Management

PLM provides project-level financial context and governance. It is not necessarily the accounting ledger.

Track separately:
- Original approved budget.
- Revised approved budget.
- Actual spend.
- Committed spend.
- Remaining budget.
- Forecast spend.
- Cost allocations by organization/department/cost center.
- Funding source and funding period.
- Currency and exchange-rate reference where applicable.
- Approval records and effective dates.

**Budget is not quota.**
- Budget is a financial limit.
- Quota is a capacity/quantity limit, such as 100 TiB object storage, 50 TiB block storage, or 8 GPUs.

RMS owns operational quotas and resource allocations. PLM may display RMS data and enforce project approval rules before sending a request.

Budget changes must be formal change requests with impact assessment and approvals. Do not rewrite old budget values without retaining the prior approved versions.

---

# 10. Resource Management Integration

PLM does not provision Ceph, OpenStack, Kubernetes, GPUs, networks, or storage directly.

Expected flow:

```text
User -> PLM project -> Resource request -> Approval
     -> RMS policy/quota/budget validation
     -> RMS provisioning workflow
     -> Data Storage / OpenStack / Kubernetes / Ceph
     -> RMS allocation and status
     -> PLM project resource view
```

PLM resource records are references or projections of RMS allocations:
- RMS resource ID.
- Project ID.
- Organization ID.
- Resource type.
- Requested quantity/capacity.
- Approved allocation.
- Current status.
- Owner.
- Cost center.
- Classification.
- Region/zone.
- Start/end dates.
- Link to RMS request and operation.

RMS must remain authoritative for allocation and lifecycle. PLM must not claim an allocation is provisioned until RMS confirms it.

Support resource request status and asynchronous operation tracking. Long-running operations should expose job/operation IDs and status.

---

# 11. Project Transfer and Ownership Governance

## 11.1 Transfer principles

A project transfer is a formal governance workflow, not a direct update to `owner_organization_id`.

Distinguish:
- Project ownership transfer.
- Project manager handover.
- Primary department change.
- Department participation change.
- Shared collaboration agreement.
- Resource ownership transfer.
- Project split.
- Project merge.
- Spin-off.

Each is a different business operation and must have its own policy and audit trail.

## 11.2 Project Transfer Request (PTR)

A PTR must capture:
- Project and current owner.
- Proposed receiving organization and primary department.
- Requestor and reason.
- Proposed effective date.
- Current and proposed project manager/sponsor as applicable.
- Impact assessment.
- Resource disposition plan.
- Budget and cost allocation plan.
- Membership and external collaborator review.
- Data classification and sharing review.
- Required approvals.
- Execution plan and reconciliation result.

## 11.3 Required transfer workflow

```text
DRAFT
  -> SUBMITTED
  -> VALIDATING
  -> IMPACT_ASSESSMENT
  -> PENDING_CURRENT_OWNER_APPROVAL
  -> PENDING_RECEIVING_OWNER_ACCEPTANCE
  -> PENDING_FINANCE_APPROVAL
  -> PENDING_RMS_VALIDATION
  -> PENDING_SECURITY_DATA_GOVERNANCE
  -> APPROVED
  -> SCHEDULED
  -> EXECUTING
  -> RECONCILING
  -> COMPLETED
```

Support `REJECTED`, `CANCELLED`, `FAILED`, `PARTIALLY_COMPLETED`, and `MANUAL_REVIEW_REQUIRED` outcomes.

Approval stages may be conditional based on policy. Do not require irrelevant approvals for every transfer, but do not skip required approvals.

## 11.4 Transfer impact assessment

Review:
- Project members and roles.
- Participating departments.
- Budget, cost centers, funding commitments, and purchase obligations.
- RMS resource allocations, quotas, and commitments.
- Storage ownership and access.
- Compute, VM, Kubernetes, GPU, and network dependencies.
- Data Sharing agreements and external users.
- Classification, legal hold, retention, and compliance.
- Running workloads and service dependencies.
- Backups, snapshots, replicas, and recovery ownership.
- Integrations, secrets, service accounts, and automation.
- Open issues, risks, deliverables, and contracts.

## 11.5 Resource disposition

For each project resource, explicitly choose:
- **TRANSFER:** receiving organization accepts ownership and RMS executes an approved ownership change.
- **RETAIN:** existing organization retains resource ownership and shares access under a documented agreement.
- **DECOMMISSION:** resource is retired only after retention, legal hold, backup, and approval checks.

Do not automatically transfer all resources with the project.

Examples:
- RGW bucket: review bucket metadata, policy, ownership and credentials.
- RBD volume attached to a running VM: coordinate with OpenStack/Cinder and workload owners; do not force an unsafe live ownership change.
- CephFS: review subvolume and POSIX ACLs.
- Kubernetes namespace: review owner, RBAC, quotas, service accounts, secrets, and workloads.
- GPU allocation: RMS validates new owner quota and capacity.
- Snapshots/backups: preserve retention, lineage, and recovery obligations.
- External researcher grants: explicitly revalidate sponsor, agreement, classification, and expiry.

Replication is not backup. Resource access expiry is not resource deletion.

## 11.6 Approval matrix

| Change | Required decision-makers (policy-driven) |
|---|---|
| Project manager change | Current project owner |
| Primary department change | Current owner and receiving department |
| Organization ownership transfer | Current owner and receiving owner |
| Budget/cost-center transfer | Finance representatives |
| Resource ownership transfer | RMS/resource owner |
| Classification change | Security/data governance |
| External access change | Project owner and data owner; security/legal where required |
| Legal hold or retention change | Legal/compliance |
| Decommissioning | Resource owner, project owner, retention/compliance as applicable |

## 11.7 Distributed execution and recovery

A transfer spans independent systems. Do not pretend it is one ACID transaction.

Use a durable workflow with:
- Persisted state and step history.
- Idempotency keys.
- Correlation IDs.
- Retry policy with bounded backoff.
- Explicit timeout handling.
- Per-step results.
- Compensating actions only where safe.
- Manual recovery for non-reversible or ambiguous actions.
- Reconciliation after execution.
- Operator-visible failure reason and recovery instructions.

A transfer must not be marked `COMPLETED` until required downstream systems have confirmed the expected state or an approved exception has been recorded.

---

# 12. Project Lineage: Split, Merge, and Spin-off

Support project relationships:
- `SPLIT_FROM`
- `MERGED_INTO`
- `SPUN_OFF_FROM`
- `SUCCESSOR_OF`
- `DERIVED_FROM`
- Other explicitly governed relation types as needed.

For a split:
- Create new project records with new immutable IDs.
- Link each child project to the original.
- Define which deliverables, budgets, resources, members, and obligations are assigned to each child.
- Preserve the original project's history.
- Mark the original project as `SPLIT` or another appropriate state.

For a merge:
- Identify the surviving project.
- Link predecessor projects to the survivor.
- Preserve all source histories and origin records.
- Reconcile members, budgets, resources, classifications, agreements, and obligations.

Never erase predecessor project identity or history.

---

# 13. Closure, Cancellation, Suspension, and Reopening

## 13.1 Closure

Closure must include:
- Deliverable and acceptance status.
- Outstanding financial commitments.
- Resource inventory and disposition.
- Access and external grant review.
- Data retention and legal hold.
- Backup/snapshot requirements.
- Contractual and compliance obligations.
- Final approvals.
- Closure reason and effective date.

Closure does not automatically delete data or resources.

## 13.2 Cancellation

Cancellation should:
- Stop new provisioning requests.
- Cancel pending workflows where safe.
- Review already provisioned resources.
- Revoke access according to policy.
- Preserve records and evidence.
- Follow retention and legal requirements.

## 13.3 Suspension / On hold

Define whether workloads continue, whether new resources can be provisioned, which memberships remain, and how spending is controlled. These decisions must be explicit and auditable.

## 13.4 Reopening

Require approval and checks for:
- Current owner and responsible manager.
- Funding and budget.
- RMS quota and capacity.
- Existing resources and their condition.
- Membership validity.
- Data classification and external agreements.
- Retention and legal obligations.

---

# 14. Audit, Event Sourcing, and Historical Queries

## 14.1 History requirements

PLM must answer:
- Who created the project?
- Who sponsored and originally funded it?
- Who originally owned it?
- Who owns it now?
- Why was ownership transferred?
- Who approved the transfer?
- Which departments participated at a particular date?
- Who had access at a particular date?
- What was the approved budget during a period?
- Which resources were allocated, retained, transferred, or decommissioned?
- What was the project state at a given time?

## 14.2 Event structure

A project event should include:
- Event UUID.
- Project UUID.
- Event type and schema version.
- Actor Talaan user ID or service identity.
- Actor organization/department/role context at event time.
- Event timestamp.
- Effective date/time.
- Before and after values or domain-specific payload.
- Reason/justification.
- Approval and change-request references.
- Correlation ID and causation ID.
- Source system.
- Result/status.
- Optional integrity metadata.

## 14.3 Persistence strategy

Use a pragmatic event-history architecture:
- PostgreSQL current-state tables for efficient application queries.
- Append-only project event journal for material changes.
- Transactional outbox to publish events reliably.
- Historical snapshots or projections where needed for efficient point-in-time queries.
- Tamper-evident audit controls and restricted access to event mutation.

This does not require implementing full event sourcing for every table. Use event sourcing where historical reconstruction and governance justify it. Keep ordinary read models efficient.

Event insertion and corresponding current-state mutation must be committed atomically in the same database transaction when they belong to the same PLM operation.

Corrections must create correction/reversal events with references to the original event. Do not silently edit or delete audit history.

---

# 15. Functional Modules

The web application should provide the following modules:

1. **Dashboard**
   - Projects by status, organization, department, and classification.
   - Pending approvals and transfer requests.
   - Budget summaries and exceptions.
   - Resource allocation summaries from RMS.
   - Expiring memberships and external access indicators.
   - Recent project events and operational warnings.

2. **Projects**
   - Search, filter, sort, create, view, update through governed actions.
   - Project overview, status, owner, primary department, sponsor, manager, classification.
   - Lifecycle timeline and project metadata.

3. **Organizations and Departments**
   - Read-only or synchronized views from Talaan.
   - Show affected projects when organizational structure changes.
   - Never become a second organization master.

4. **Membership and Roles**
   - Members, roles, effective dates, expiry, sponsors.
   - Add/remove/change role through authorization and approval policy.
   - Logical project groups.

5. **Departments and Participation**
   - Primary and participating departments.
   - Participation dates, purpose, and cost allocation references.

6. **Finance**
   - Original/revised budgets, actuals, commitments, forecasts.
   - Cost allocations and change requests.
   - Clear distinction between budget and RMS quota.

7. **Resources**
   - Read-only/project-scoped RMS resource view.
   - Resource requests and allocation statuses.
   - Links to RMS operations.
   - No direct provider administration.

8. **Governance**
   - Project proposals and approvals.
   - Change requests.
   - Project transfer requests.
   - Ownership and responsibility changes.
   - Suspension, closure, cancellation, and reopening.

9. **Audit and History**
   - Project event timeline.
   - Historical state query.
   - Actor, reason, before/after, approval evidence.
   - Export under permission controls.

10. **Project Lineage**
    - Split/merge/spin-off relationships.
    - Relationship graph and predecessor/successor navigation.

11. **Administration**
    - Configurable project types, classifications, role definitions, approval policies, and workflow policies.
    - Integration health and reconciliation status.
    - Administrative actions must be audited.

---

# 16. API Design

Use versioned REST APIs with OpenAPI as the contract. Use consistent pagination, filtering, sorting, validation errors, and correlation IDs.

Illustrative endpoint groups:

```http
GET    /v1/projects
POST   /v1/projects
GET    /v1/projects/{project_id}
PATCH  /v1/projects/{project_id}
POST   /v1/projects/{project_id}/submit
POST   /v1/projects/{project_id}/approve
POST   /v1/projects/{project_id}/reject
POST   /v1/projects/{project_id}/activate
POST   /v1/projects/{project_id}/suspend
POST   /v1/projects/{project_id}/close
POST   /v1/projects/{project_id}/reopen

GET    /v1/projects/{project_id}/members
POST   /v1/projects/{project_id}/members
PATCH  /v1/projects/{project_id}/members/{membership_id}
DELETE /v1/projects/{project_id}/members/{membership_id}

GET    /v1/projects/{project_id}/departments
POST   /v1/projects/{project_id}/departments
POST   /v1/projects/{project_id}/departments/{department_id}/leave

GET    /v1/projects/{project_id}/budgets
POST   /v1/projects/{project_id}/budget-change-requests
GET    /v1/projects/{project_id}/resources
POST   /v1/projects/{project_id}/resource-requests

POST   /v1/projects/{project_id}/transfer-requests
GET    /v1/transfer-requests
GET    /v1/transfer-requests/{request_id}
POST   /v1/transfer-requests/{request_id}/submit
POST   /v1/transfer-requests/{request_id}/approve
POST   /v1/transfer-requests/{request_id}/reject
POST   /v1/transfer-requests/{request_id}/cancel
POST   /v1/transfer-requests/{request_id}/execute
GET    /v1/transfer-requests/{request_id}/operations

GET    /v1/projects/{project_id}/history
GET    /v1/projects/{project_id}/history/at?timestamp=...
GET    /v1/events/{event_id}

GET    /v1/projects/{project_id}/relationships
POST   /v1/projects/{project_id}/relationships

GET    /v1/approvals
GET    /v1/approvals/{approval_id}
POST   /v1/approvals/{approval_id}/decision

GET    /v1/integrations/health
POST   /v1/integrations/reconcile
```

Use semantic actions for state transitions rather than allowing clients to patch protected fields such as `status`, `owner_organization_id`, or `primary_department_id` directly.

Use:
- Idempotency keys for create/execute operations that may be retried.
- Optimistic concurrency (ETag/version) for updates.
- Stable error codes.
- Request/correlation IDs.
- Strict request validation.
- Rate limiting and authorization.
- OpenAPI-generated client contracts where useful.

---

# 17. Suggested Data Model

The following is a domain baseline, not a mandate to create every table before validating requirements.

## 17.1 Core entities

- `projects`
- `project_origins`
- `project_ownership_history`
- `project_department_participation`
- `project_department_history`
- `project_members`
- `project_roles`
- `project_groups`
- `project_group_members`
- `project_budgets`
- `project_budget_versions`
- `project_cost_allocations`
- `project_resource_references`
- `project_resource_requests`
- `project_transfer_requests`
- `project_transfer_approvals`
- `project_resource_transfer_items`
- `project_approvals`
- `project_change_requests`
- `project_relationships`
- `project_events`
- `project_audit_events`
- `integration_outbox`
- `integration_inbox` or equivalent deduplication store
- `external_collaborator_sponsorships`
- `project_classifications` or policy references
- `workflow_instances` / durable workflow metadata if not fully owned by workflow engine

## 17.2 Important fields and constraints

`projects`:
- `id` UUID primary key.
- `project_code` unique, immutable.
- `name`, `description`, `objective`.
- `status`, `classification`.
- `owner_organization_id` (Talaan ID).
- `primary_department_id` (Talaan ID).
- sponsor/manager/technical lead stable identity references.
- `version`, `created_at`, `updated_at`.

`project_origins`:
- Project ID unique.
- Initiator ID and historical org/department references.
- Sponsor and original owner/department.
- Proposal reference, justification, original budget/currency.
- Initiation/approval timestamps and approval reference.

`project_members`:
- Membership ID, project ID, Talaan user ID, role ID.
- Status, valid-from, valid-until.
- Added-by, removal reason, approval reference.
- Prevent overlapping active memberships where policy requires.

`project_department_participation`:
- Project ID, Talaan department ID.
- Participation type (primary/participating) or use a separate primary field plus participation table.
- Effective period and purpose.
- Approval reference.

`project_ownership_history`:
- Project ID, old/new organization IDs, effective period, reason, transfer request ID, approval reference.
- Enforce only one current ownership period.

`project_events`:
- Immutable event ID, project ID, type, schema version, actor, timestamps, effective date, payload, reason, approval reference, correlation/causation IDs.

`project_transfer_requests`:
- Request ID, project ID, source/target organization and department.
- Requestor, reason, proposed effective date.
- State, impact assessment, execution status, version.

`project_resource_transfer_items`:
- Transfer request ID, RMS resource ID, disposition (TRANSFER/RETAIN/DECOMMISSION), owner decision, RMS validation and execution status.

## 17.3 Data integrity rules

- One current owner per project.
- One current primary department per project.
- Primary department normally belongs to current owner organization, unless an approved exception exists.
- Multiple participating departments are allowed.
- Project membership is independent of Talaan department membership.
- Resource ownership and access are independent from project ownership.
- Financial allocations are effective-dated.
- Event and current-state update are atomic for a single PLM operation.
- No destructive deletion of projects or material history.
- All state changes pass through domain validation.
- All cross-system operations are idempotent and correlated.
- External references use immutable IDs.
- Use database constraints where possible and application validation for cross-system rules.

---

# 18. Integration Contracts and Event Design

## 18.1 Talaan integration

Read:
- User identity and status.
- Organization and department identity.
- Current hierarchy and display information.
- Organizational change events.

Do not write organizational changes from PLM unless a specifically authorized Talaan workflow is designed for that purpose.

## 18.2 Keycloak integration

- PLM Web is an OIDC client.
- PLM API validates access tokens.
- Validate signature via JWKS, issuer, audience, expiration, and relevant scopes/roles.
- Use a stable Talaan user ID claim or a trusted identity mapping.
- Do not assume Keycloak `sub` equals Talaan UUID.
- Treat org/department claims as potentially stale context.
- Resolve current project membership and sensitive permissions from PLM.
- Avoid placing all project memberships in JWTs.
- Use short-lived access tokens and secure refresh/session handling.

## 18.3 RMS integration

- PLM submits approved project resource requests.
- RMS validates quota, budget policy, capacity, and resource policy.
- RMS provisions through its own workers/adapters.
- PLM consumes resource state and usage projections.
- Use request IDs and idempotency keys.
- Support asynchronous operations and reconciliation.

## 18.4 Data Sharing integration

- PLM supplies project context, owner decisions, classification and membership context.
- Data Sharing owns sharing agreement and grant lifecycle.
- Expiry and revocation must be enforced by Data Sharing and relevant resource systems.
- Project transfer triggers revalidation of sharing agreements and external users.

## 18.5 Event patterns

Use transactional outbox for reliable event publication. Suggested event names:

```text
plm.project.created.v1
plm.project.submitted.v1
plm.project.approved.v1
plm.project.activated.v1
plm.project.owner_changed.v1
plm.project.department_joined.v1
plm.project.department_left.v1
plm.project.member_added.v1
plm.project.member_removed.v1
plm.project.budget_changed.v1
plm.project.resource_request_submitted.v1
plm.project.transfer_approved.v1
plm.project.transfer_completed.v1
plm.project.suspended.v1
plm.project.closed.v1
plm.project.relationship_created.v1
```

Event consumers must deduplicate by event ID and tolerate retries and out-of-order delivery. Include schema versions and compatibility policy. Do not introduce Kafka solely because events exist; PostgreSQL outbox plus a suitable publisher is sufficient initially.

---

# 19. Technology Architecture

Use this as the default stack unless the repository already has a justified, working standard.

## 19.1 Frontend

- Next.js with TypeScript.
- Tailwind CSS.
- shadcn/ui.
- Accessible components and responsive layout.
- Generated or typed API client.
- OIDC integration with Keycloak using a maintained library.
- Server-side authorization checks where applicable, but API remains the enforcement boundary.

## 19.2 Backend

- Go.
- REST API.
- OpenAPI specification.
- Clear domain/service/repository/integration boundaries.
- Structured logging and distributed tracing.
- Background workers for outbox delivery and reconciliation.
- Durable workflow engine for long-running governance processes.

## 19.3 Persistence

- PostgreSQL as the system-of-record database.
- Database migrations checked into version control.
- Append-only event/audit journal.
- Transactional outbox/inbox.
- Redis only if a concrete caching, rate-limiting, or coordination need exists.
- Avoid storing secrets in ordinary application tables.

## 19.4 Workflow engine

Temporal is a strong candidate for long-running project transfer and multi-system workflows. It is not mandatory if the repository already has a proven durable workflow engine.

If using Temporal:
- Workflow code must be deterministic.
- Activities must be idempotent.
- Persist business state in PLM's database; do not make workflow history the only business record.
- Provide cancellation, retry, timeout, and manual recovery behavior.
- Version workflows safely.

For simpler workflows, a PostgreSQL-backed state machine may be used initially, provided it supports durable execution, retries, idempotency, and operator recovery.

## 19.5 Policy engine

Use a policy abstraction. OPA may be adopted for centralized RBAC/ABAC if justified. Policies must be version-controlled and tested.

## 19.6 Observability

- Prometheus metrics.
- OpenTelemetry traces.
- Structured JSON logs.
- Grafana dashboards.
- Alerting for failed workflows, outbox lag, integration failures, reconciliation drift, approval backlog, and API errors.
- Audit logs must be distinct from ordinary diagnostic logs.

## 19.7 Delivery and operations

- Containerized services.
- Kubernetes deployment.
- Helm chart or existing deployment standard.
- ArgoCD/GitOps where available.
- Config and secrets separated.
- External PostgreSQL support.
- Readiness, liveness, and startup probes.
- Resource requests/limits.
- Pod security context and non-root execution.
- Network policies.
- TLS for service-to-service communication.
- Backup/restore and disaster-recovery procedures.
- Database migration and rollback strategy.
- No destructive deployment hooks.

---

# 20. Security and Compliance Requirements

1. OIDC authentication through Keycloak.
2. Strict JWT validation: signature, issuer, audience, expiry, and required claims.
3. Backend authorization on every protected operation.
4. Least-privilege service identities for Talaan, RMS, Data Sharing, and other integrations.
5. No Ceph, OpenStack, Kubernetes, or database administrator credentials in browser code or CLI configuration.
6. Secrets stored in an appropriate secret manager and injected at runtime.
7. TLS in transit; database encryption at rest according to platform standards.
8. Secure cookies, CSRF protection where relevant, CORS allowlists, and CSP.
9. Input validation, output encoding, and protection against injection.
10. Rate limits and abuse controls for authentication and sensitive APIs.
11. Audit sensitive reads/exports as required by policy.
12. Tamper-evident audit retention and restricted mutation/deletion privileges.
13. Data classification and retention policies.
14. External collaborator expiry and sponsor validation.
15. Separation of duties for high-impact approvals.
16. Break-glass access must be time-bound, justified, and audited.
17. Avoid logging secrets, tokens, credentials, or unnecessary personal data.
18. Threat model project transfer, ownership changes, role escalation, and cross-organization data exposure.

---

# 21. Non-functional Requirements

## Reliability
- Durable workflows.
- Idempotent APIs and consumers.
- Transactional outbox.
- Retry and reconciliation.
- Graceful handling of downstream outages.
- No false success for incomplete cross-system operations.

## Performance
- Pagination for all list endpoints.
- Indexed project code, status, owner, department, membership and effective-date queries.
- Avoid N+1 integration calls.
- Cache directory display data with explicit freshness.
- Efficient history queries using snapshots/projections where necessary.

## Scalability
- Stateless API replicas.
- Background worker scaling.
- Database connection pooling.
- Partition event/audit tables only when measured scale justifies it.
- Keep external integrations asynchronous when possible.

## Maintainability
- Domain boundaries and documented invariants.
- Versioned APIs and events.
- Automated migrations and tests.
- Architecture decision records.
- Reproducible local development.
- No unnecessary microservice decomposition.

## Accessibility and usability
- Keyboard-accessible workflows.
- Clear approval and state indicators.
- Explain why an action is unavailable.
- Show effective dates, actors, reasons, and impact.
- Avoid UI that allows an operator to bypass governance accidentally.

---

# 22. Testing Strategy and Acceptance Criteria

## 22.1 Required test layers

- Unit tests for domain rules and state transitions.
- Repository/database integration tests using PostgreSQL.
- API contract tests from OpenAPI.
- Authentication and authorization tests.
- Workflow tests, including retries and failure recovery.
- Integration contract tests with mocked Talaan, RMS, Keycloak and Data Sharing.
- End-to-end tests for critical user journeys.
- Migration tests from an empty database and previous supported schema.
- Security tests for cross-project and cross-organization access.
- Load tests for project search, membership queries, history and dashboard endpoints.

## 22.2 Essential acceptance scenarios

1. Create a project and preserve initiator, original owner, sponsor, and initial department.
2. Submit, review, approve, and activate a project.
3. Add multiple participating departments while maintaining one primary department.
4. Add a user to multiple projects without changing their Talaan department.
5. Ensure department membership alone does not grant project access.
6. Change a project manager while preserving the original manager history.
7. Transfer project ownership through the complete approval workflow.
8. Reject a transfer and verify no ownership mutation occurred.
9. Fail a downstream RMS operation and verify durable recovery and no false completion.
10. Transfer some resources, retain others, and decommission only approved resources.
11. Preserve historical cost allocations after transfer.
12. Handle initiator departure without losing provenance.
13. Handle department dissolution and identify affected projects.
14. Expire an external collaborator and trigger required downstream revocation.
15. Suspend and reopen a project through approval.
16. Close a project without deleting its data or history.
17. Split a project and preserve lineage.
18. Merge projects and preserve predecessor histories.
19. Query the project state and membership at a historical timestamp.
20. Verify corrections are represented as correction/reversal events.
21. Verify duplicate API requests and duplicate events do not create duplicate actions.
22. Verify JWT audience/issuer/signature/expiry failures are rejected.
23. Verify one project cannot access another project's members, budgets, resources or audit data without authorization.

## 22.3 Definition of done

A feature is not done merely because its UI exists. It must include:
- Domain validation.
- Backend authorization.
- Persistence and migration.
- Audit/event recording.
- API contract and documentation.
- Error and retry behavior.
- Automated tests.
- Observability.
- User-facing state and failure explanations.
- Relevant integration and security checks.

---

# 23. Delivery Roadmap

Deliver in vertical slices. Do not build every screen first and postpone domain integrity.

## Phase 0 — Repository and architecture assessment
- Inspect existing repository, code, branches, issues, docs and deployment manifests.
- Identify existing stack and conventions.
- Preserve working implementation.
- Create architecture decision records for any material choices.
- Produce a gap analysis against this specification.
- Create a prioritized backlog with dependencies and acceptance criteria.

## Phase 1 — Foundation
- Repository structure and development environment.
- PostgreSQL schema and migrations.
- Go API skeleton and health endpoints.
- Next.js shell and design system.
- OpenAPI generation/validation.
- Keycloak OIDC integration.
- JWT validation and identity mapping.
- Structured logs, metrics and tracing.
- CI pipeline and baseline security checks.

## Phase 2 — Project core
- Project create/read/update with controlled fields.
- Project code and immutable IDs.
- Project origins/provenance.
- Lifecycle state machine.
- Talaan organization/user/department lookup integration.
- Project list/search/detail.
- Unit and integration tests.

## Phase 3 — Membership and department participation
- Project roles.
- Membership lifecycle and expiry.
- Multiple participating departments.
- Primary department invariant.
- Project groups.
- Backend authorization tests.
- Talaan event synchronization and reconciliation.

## Phase 4 — Governance and approvals
- Configurable approval policies.
- Proposal/review/approval flows.
- Change requests.
- Project manager and primary department changes.
- Audit timeline.
- Separation-of-duties controls.

## Phase 5 — Finance
- Original and revised budgets.
- Cost allocations.
- Commitments/actuals/forecasts projections as available.
- Budget change requests and approvals.
- Clear RMS quota separation.

## Phase 6 — RMS integration
- Resource request API/client.
- Project-linked resource requests.
- RMS quota/capacity validation.
- Asynchronous operation status.
- Resource projections in PLM.
- Outbox, retries and reconciliation.

## Phase 7 — Project transfer
- PTR creation and impact assessment.
- Approval matrix.
- Resource disposition plan.
- Durable execution workflow.
- RMS and Data Sharing integration.
- Reconciliation and manual recovery.
- Full acceptance tests for partial failure.

## Phase 8 — Sharing and external collaborators
- External sponsorship and validity.
- Data Sharing integration.
- Expiry and revocation events.
- Classification and approval checks.
- Audit and reconciliation.

## Phase 9 — Lineage, closure and historical queries
- Split/merge/spin-off relationships.
- Closure/cancellation/suspension/reopening.
- Point-in-time historical state.
- History snapshots/projections if needed.
- Export controls.

## Phase 10 — Production hardening and release
- Threat model and security testing.
- Load and resilience testing.
- Backup/restore and disaster recovery.
- Dashboards and alerts.
- Operational runbooks.
- Helm/GitOps deployment.
- Upgrade and rollback procedure.
- Release checklist and user documentation.

Prioritize a coherent MVP: project identity and provenance, lifecycle, Talaan/Keycloak integration, membership, departments, approvals, and audit history. RMS resource views and transfer execution should follow once their contracts and failure semantics are agreed.

---

# 24. Suggested Repository Structure

Adapt to the existing repository. Do not restructure working code merely to match this example.

```text
plm/
├── README.md
├── CONTRIBUTING.md
├── SECURITY.md
├── LICENSE
├── Makefile
├── .env.example
├── .gitignore
├── docs/
│   ├── product/
│   │   ├── requirements.md
│   │   ├── domain-glossary.md
│   │   ├── lifecycle.md
│   │   └── acceptance-criteria.md
│   ├── architecture/
│   │   ├── overview.md
│   │   ├── context-and-boundaries.md
│   │   ├── data-model.md
│   │   ├── integrations.md
│   │   ├── security.md
│   │   └── decisions/
│   ├── workflows/
│   │   ├── project-initiation.md
│   │   ├── project-transfer.md
│   │   ├── budget-change.md
│   │   ├── closure.md
│   │   └── external-collaboration.md
│   ├── api/
│   │   └── openapi.yaml
│   ├── operations/
│   │   ├── deployment.md
│   │   ├── backup-restore.md
│   │   ├── troubleshooting.md
│   │   └── runbooks/
│   └── plans/
│       ├── roadmap.md
│       └── backlog.md
├── apps/
│   └── web/
│       ├── app/
│       ├── components/
│       ├── features/
│       ├── lib/
│       ├── hooks/
│       ├── tests/
│       └── package.json
├── services/
│   └── api/
│       ├── cmd/
│       │   └── plm-api/
│       ├── internal/
│       │   ├── domain/
│       │   │   ├── project/
│       │   │   ├── membership/
│       │   │   ├── governance/
│       │   │   ├── finance/
│       │   │   ├── transfer/
│       │   │   └── lineage/
│       │   ├── application/
│       │   ├── ports/
│       │   ├── adapters/
│       │   │   ├── postgres/
│       │   │   ├── keycloak/
│       │   │   ├── talaan/
│       │   │   ├── rms/
│       │   │   └── data_sharing/
│       │   ├── transport/
│       │   │   └── http/
│       │   ├── authz/
│       │   ├── events/
│       │   ├── workflows/
│       │   └── observability/
│       ├── migrations/
│       ├── api/
│       ├── tests/
│       ├── go.mod
│       └── Dockerfile
├── workers/
│   ├── outbox-publisher/
│   ├── reconciliation/
│   └── workflow-worker/
├── contracts/
│   ├── events/
│   ├── openapi/
│   └── schemas/
├── deploy/
│   ├── helm/
│   │   └── plm/
│   ├── kubernetes/
│   └── argocd/
├── infra/
│   ├── dev/
│   └── test/
├── scripts/
└── .github/
    └── workflows/
```

Possible monorepo tooling:
- `pnpm` for frontend package management.
- Go modules for backend.
- `Makefile` as a consistent developer interface.
- Docker Compose for local PostgreSQL and optional dependencies.
- Helm and ArgoCD manifests for deployment.

Do not introduce a separate service for every domain module. Start with a modular monolith API plus independently scalable workers. Extract services only when there is a demonstrated operational or ownership need.

---

# 25. Development Dependencies

## Required for core development
- Go toolchain (pin a supported version in repository/toolchain configuration).
- Node.js LTS and pnpm.
- PostgreSQL (supported stable release).
- Docker or Podman for local dependencies.
- Git.
- OpenAPI tooling and code generation as selected.
- Migration tool (choose one and standardize).
- Linter/formatter for Go and TypeScript.
- Test tooling and CI runner.

## Integration dependencies
- Keycloak development realm/client.
- Talaan test endpoint or contract-faithful mock.
- RMS test API or mock server.
- Data Sharing test API or mock server.
- Temporal only if selected for durable workflows.
- OPA only if selected for policy evaluation.

## Production platform dependencies
- Kubernetes.
- Ingress/gateway and TLS.
- PostgreSQL service with backup/restore.
- Secret manager.
- Prometheus/OpenTelemetry/Grafana stack.
- ArgoCD or equivalent GitOps controller.
- Network policies and service identity.

Pin versions in the actual repository. Do not assume a latest version without checking compatibility. Avoid introducing dependencies until the relevant phase requires them.

---

# 26. Engineering Principles and Guardrails

1. Inspect before changing. Understand the existing codebase and preserve working behavior.
2. Build from the current repository state; do not replace the project with a fresh scaffold unless explicitly approved.
3. Do not make destructive database, cluster, storage, or deployment changes without explicit approval.
4. Do not drop databases, delete persistent volumes, reset clusters, or rotate production secrets as part of routine implementation.
5. Do not bypass authentication or authorization to make tests pass.
6. Do not put secrets in source control, logs, examples, or frontend bundles.
7. Do not use mutable usernames, DNs, names, or email addresses as permanent foreign keys.
8. Do not allow clients to directly mutate protected lifecycle/ownership fields.
9. Do not claim cross-system completion until downstream confirmation and reconciliation.
10. Make all cross-system operations idempotent and observable.
11. Preserve history and provenance.
12. Do not overengineer: use a modular monolith first, PostgreSQL outbox initially, and add Kafka or more services only with evidence.
13. Keep API and UI behavior aligned with the domain state machine.
14. Every high-impact workflow must have failure, retry, cancellation, and manual-recovery semantics.
15. Maintain documentation and tests alongside implementation.

---

# 27. Immediate Backlog: First Engineering Iteration

Claude Code should begin by inspecting the repository and producing a verified inventory. Then implement in this order, adapting to existing code:

1. Repository and architecture assessment.
2. Gap analysis against this specification.
3. Proposed target architecture and ADRs for unresolved decisions.
4. Prioritized backlog with dependencies, risk, effort and acceptance criteria.
5. Database model for projects, origins, memberships, departments, events, and outbox.
6. Project lifecycle domain model and tests.
7. Project CRUD and controlled lifecycle API.
8. Keycloak authentication and stable Talaan identity mapping.
9. Talaan read integration for users, organizations and departments.
10. Project UI: list, create, detail, overview, members, departments, history.
11. Approval foundation and audit timeline.
12. CI, local development, deployment and operational documentation.

Do not start full project-transfer automation until project identity, ownership, event history, integration contracts, and failure semantics are implemented and tested.

---

# 28. Open Decisions to Validate During Repository Assessment

Do not silently guess. Inspect existing implementation and document recommendations for:
- Existing repository layout and chosen frontend/backend framework.
- Whether the backend is already Go or another language.
- Whether Temporal or another workflow engine is already deployed.
- Keycloak realm/client naming and token claim contract.
- Talaan API endpoints, LDAP schema, stable ID claim and event mechanism.
- RMS API and resource ownership contract.
- Data Sharing API and revocation contract.
- Project code format and numbering authority.
- Project classification taxonomy.
- Approval policy configurability and delegation rules.
- Finance integration source and currency requirements.
- Data retention, legal hold and audit retention requirements.
- Multi-region and disaster-recovery requirements.
- Expected project/member/event scale and performance SLOs.

For each decision, record:
- Current evidence.
- Options.
- Recommendation.
- Trade-offs.
- Migration impact.
- ADR reference.

---

# 29. Success Criteria

The PLM project is successful when the organization can reliably:
- Create a project with permanent identity and complete provenance.
- Identify its current and historical owner, primary department, participants, sponsor and responsible people.
- Govern project membership and access without confusing organization membership with project authorization.
- Track budgets and cost allocations over time.
- Request and observe resources through RMS without bypassing RMS.
- Transfer project ownership through controlled approvals and safe resource disposition.
- Handle external collaborators with sponsorship, expiry and revocation.
- Suspend, close, reopen, split, merge and archive projects without losing history.
- Reconstruct project state at a historical point in time.
- Recover safely from partial downstream failures.
- Demonstrate who did what, when, why, and under whose approval.

This document is the baseline product and architecture specification. Where the repository contains existing behavior that conflicts with it, Claude Code must report the conflict and propose a migration path rather than silently deleting or replacing working functionality.


---

# 30. Mandatory Architecture: Domain-Driven Design and Hexagonal Architecture

The PLM implementation must follow **Domain-Driven Design (DDD)** and **Hexagonal Architecture (Ports and Adapters)**. These are mandatory architectural constraints, not optional suggestions.

## 30.1 Domain-Driven Design

Organize the code around business capabilities and bounded contexts, not around technical layers alone.

Core PLM bounded contexts should include:
- Project Identity and Lifecycle
- Project Provenance and History
- Project Membership and Roles
- Organization and Department References
- Governance and Approvals
- Project Finance and Cost Allocation
- Project Transfer
- Project Lineage
- Resource Request Coordination
- External Collaboration and Sharing Coordination

Keep the domain model independent of HTTP, PostgreSQL, Keycloak, Talaan, RMS, Temporal, Kubernetes, and UI frameworks.

Define:
- Aggregates and aggregate roots.
- Entities and value objects.
- Domain services where behavior does not naturally belong to one entity.
- Domain events for meaningful business facts.
- Repository interfaces owned by the domain/application boundary.
- Explicit invariants and state transitions.
- Bounded-context contracts and integration events.

Avoid an anemic domain model where all business rules are scattered across handlers, controllers, ORM models, or frontend code.

Do not create an aggregate that is so large that every project operation locks or loads the entire project graph. Choose aggregate boundaries based on consistency requirements. For example, project ownership changes, membership changes, and resource operations may be separate aggregates/workflows coordinated through application services.

## 30.2 Hexagonal Architecture

Use the following dependency direction:

```text
Driving Adapters
  HTTP handlers / CLI if added / scheduled jobs / message consumers
                   |
                   v
Application Layer
  Use cases / commands / queries / orchestration / authorization checks
                   |
                   v
Domain Layer
  Aggregates / entities / value objects / domain services / domain events

Outbound Ports defined inward:
  ProjectRepository
  UnitOfWork
  IdentityDirectory
  OrganizationDirectory
  ResourceManagement
  DataSharing
  EventPublisher
  WorkflowEngine
  Clock
  IDGenerator

Outbound Adapters:
  PostgreSQL / SQL
  Keycloak
  Talaan LDAP/API
  RMS API
  Data Sharing API
  Temporal or selected workflow engine
  Outbox publisher / event broker
```

Rules:
- Domain and application packages must not import infrastructure adapters.
- Domain code must not depend on HTTP request/response types, SQL drivers, ORM types, Keycloak SDKs, or Kubernetes clients.
- Define ports in the inner layer that needs the capability.
- Implement adapters in outer infrastructure packages.
- Keep transport DTOs separate from domain entities.
- Keep persistence models separate from domain models where coupling would compromise domain integrity.
- Do not return ORM/database models directly from API handlers.
- Keep dependency injection explicit and composition in the application entrypoint.
- Test domain behavior without PostgreSQL, Keycloak, Talaan, RMS, or Kubernetes.
- Test adapters with integration/contract tests.
- Use interfaces where they represent meaningful ports, not for every struct or function.

## 30.3 Suggested backend structure

Adapt names and module boundaries to the repository, but preserve the dependency rules:

```text
services/api/
├── cmd/
│   └── plm-api/
│       └── main.go
├── internal/
│   ├── project/
│   │   ├── domain/
│   │   ├── application/
│   │   ├── ports/
│   │   └── adapters/
│   ├── membership/
│   │   ├── domain/
│   │   ├── application/
│   │   ├── ports/
│   │   └── adapters/
│   ├── governance/
│   ├── finance/
│   ├── transfer/
│   ├── lineage/
│   ├── organization/
│   │   └── adapters/
│   │       └── talaan/
│   ├── identity/
│   │   └── adapters/
│   │       └── keycloak/
│   ├── resources/
│   │   └── adapters/
│   │       └── rms/
│   ├── sharing/
│   │   └── adapters/
│   │       └── data_sharing/
│   ├── platform/
│   │   ├── config/
│   │   ├── database/
│   │   ├── observability/
│   │   └── security/
│   └── bootstrap/
├── migrations/
├── tests/
└── go.mod
```

A modular monolith is acceptable and preferred initially. Bounded contexts may live in one deployable API while preserving independent domain boundaries. Extract a bounded context into a separate service only when there is a demonstrated need.

## 30.4 Architecture enforcement

Add automated checks where practical:
- Go package dependency rules or architecture tests.
- Import-boundary checks preventing domain-to-adapter dependencies.
- Unit tests for domain invariants.
- Contract tests for integration ports.
- ADRs for changes to bounded contexts or dependency direction.

Document the architecture with diagrams and examples in MkDocs.

---

# 31. GitHub Repository, Source Control, and CI/CD

Claude Code is authorized to create or update GitHub repositories for this project when the connected GitHub tools and permissions allow it.

## 31.1 Repository discovery and naming

First inspect the user's accessible GitHub repositories and determine whether an appropriate PLM repository already exists.

If one exists:
- Reuse it.
- Inspect its branches, issues, actions, releases and settings.
- Preserve existing work and history.

If no suitable repository exists:
- Create a repository with a clear `plm-` prefix, for example `plm-platform` or `plm-enterprise`.
- Choose a name based on the actual product scope.
- Do not create duplicate repositories.
- Use private visibility by default unless the user explicitly requests public visibility.
- Initialize with the actual implementation, documentation, license decision, README and security guidance as appropriate.

Do not publish secrets, environment files, private keys, production endpoints that should remain confidential, or sensitive infrastructure details.

## 31.2 Git practices

- Use feature branches for non-trivial work.
- Make small, logical commits.
- Write descriptive commit messages.
- Keep generated artifacts and secrets out of Git.
- Add `.gitignore`, `.dockerignore`, `.editorconfig` and repository security guidance.
- Use pull requests for significant changes when practical.
- Protect the default branch if repository permissions permit.
- Do not force-push or rewrite shared history without explicit approval.
- Keep issues/backlog synchronized with actual implementation status.

## 31.3 Required CI pipeline

Implement CI workflows in `.github/workflows/`.

At minimum, CI must run:
- Formatting checks.
- Go lint and static analysis.
- Frontend lint and type checks.
- Unit tests.
- Backend integration tests using ephemeral PostgreSQL where appropriate.
- API/OpenAPI validation.
- Database migration validation.
- Dependency vulnerability scanning.
- Secret scanning where available.
- Container image build.
- Container image vulnerability scan.
- Helm lint and template validation.
- Documentation build validation.

Use caching responsibly. Pin third-party GitHub Actions to trusted immutable versions/SHAs where feasible. Use least-privilege `GITHUB_TOKEN` permissions.

CI must fail on relevant quality or security failures. Do not make checks pass by disabling them or suppressing meaningful errors.

## 31.4 CD and release

Implement a controlled CD workflow:
- Build immutable container images.
- Tag images with commit SHA and release version.
- Publish to the selected container registry.
- Update the deployment configuration through GitOps.
- Deploy to a non-production environment first if one exists.
- Run smoke tests and health checks.
- Promote to production only under the environment's approval policy.
- Record deployed commit, image digest, chart version and deployment result.

Do not deploy mutable `latest` tags as the production source of truth.

Use GitHub Environments and required reviewers for production deployments where available. Do not store long-lived cluster-admin kubeconfigs in repository secrets. Prefer a secured GitOps pull model or short-lived, least-privilege deployment credentials.

---

# 32. MkDocs Documentation Site

The project must include a maintained documentation site built with **MkDocs**. Prefer MkDocs Material unless the repository already has a justified documentation standard.

Documentation source must live in the repository and be version-controlled.

Suggested structure:

```text
docs/
├── index.md
├── getting-started/
│   ├── prerequisites.md
│   ├── local-development.md
│   └── configuration.md
├── product/
│   ├── requirements.md
│   ├── domain-glossary.md
│   ├── lifecycle.md
│   └── acceptance-criteria.md
├── architecture/
│   ├── overview.md
│   ├── ddd-and-hexagonal.md
│   ├── bounded-contexts.md
│   ├── context-map.md
│   ├── data-model.md
│   ├── integrations.md
│   ├── security.md
│   └── decisions/
├── workflows/
│   ├── project-initiation.md
│   ├── approvals.md
│   ├── project-transfer.md
│   ├── budget-change.md
│   ├── external-collaboration.md
│   └── closure-and-reopening.md
├── api/
│   ├── overview.md
│   └── openapi.md
├── development/
│   ├── contributing.md
│   ├── testing.md
│   ├── coding-standards.md
│   └── release-process.md
├── deployment/
│   ├── kubernetes.md
│   ├── helm.md
│   ├── gitops.md
│   ├── configuration-and-secrets.md
│   └── rollback.md
└── operations/
    ├── runbooks/
    ├── monitoring-and-alerting.md
    ├── backup-and-restore.md
    ├── disaster-recovery.md
    └── troubleshooting.md
```

Required documentation:
- Product requirements and business glossary.
- DDD bounded contexts and context map.
- Hexagonal architecture and dependency rules.
- Architecture diagrams and key sequence diagrams.
- Database schema and migration process.
- API documentation.
- Authentication and authorization model.
- Talaan, Keycloak, RMS and Data Sharing integration contracts.
- Project initiation, approval, transfer, closure and recovery workflows.
- Local developer setup.
- Testing strategy.
- CI/CD process.
- Helm configuration and Kubernetes deployment.
- SRE operations, monitoring, alerting, backup, restore and rollback.

Add:
- `mkdocs.yml`
- Documentation dependencies file, such as `requirements-docs.txt` or a pinned project-standard equivalent.
- A local documentation command, for example `make docs-serve` and `make docs-build`.
- CI validation that runs `mkdocs build --strict`.

Documentation must reflect the implementation. Do not leave diagrams, commands, or configuration examples knowingly inconsistent with the deployed system.

Publish the documentation site through GitHub Pages or the existing internal documentation hosting approach, depending on repository visibility and environment policy. Do not expose internal operational details publicly if the repository or docs site is public.

---

# 33. Helm Charts and Kubernetes Deployment

The PLM must be deployable to the user's existing Kubernetes environment.

Create or adapt a Helm chart for PLM. Keep the chart focused on deploying PLM components; do not use Helm templates as a substitute for application architecture or domain logic.

Suggested chart layout:

```text
deploy/helm/plm/
├── Chart.yaml
├── values.yaml
├── values.schema.json
├── templates/
│   ├── deployment-api.yaml
│   ├── deployment-web.yaml
│   ├── deployment-worker.yaml
│   ├── service-api.yaml
│   ├── service-web.yaml
│   ├── ingress.yaml
│   ├── serviceaccount.yaml
│   ├── configmap.yaml
│   ├── secret-reference.yaml
│   ├── networkpolicy.yaml
│   ├── poddisruptionbudget.yaml
│   ├── servicemonitor.yaml
│   ├── prometheusrule.yaml
│   ├── migration-job.yaml
│   └── _helpers.tpl
└── README.md
```

Only create resources required by the actual architecture. Use external PostgreSQL, Keycloak, Talaan, RMS, secret management, ingress and observability services where they already exist in the environment.

Chart requirements:
- Configurable image registry, repository, digest/tag.
- Separate API, web and worker deployments if those are separate processes.
- Configurable replicas and autoscaling where justified.
- Resource requests and limits.
- Readiness, liveness and startup probes.
- Non-root security context and read-only root filesystem where compatible.
- ServiceAccount with least privilege.
- NetworkPolicy where supported.
- PodDisruptionBudget for highly available components.
- Ingress configuration compatible with the existing cluster ingress controller.
- TLS configuration.
- External secret references; never commit real secrets.
- External PostgreSQL configuration.
- Migration execution strategy that avoids unsafe concurrent migrations.
- Prometheus ServiceMonitor/PodMonitor and alert rules if compatible with the cluster's monitoring stack.
- Pod topology spread/anti-affinity where appropriate.
- Graceful shutdown and termination grace periods.
- Configurable environment-specific values.

Provide:
- `values.yaml` with safe defaults.
- `values.schema.json` validation.
- `values-dev.yaml`, `values-staging.yaml` and `values-production.yaml` only when those environments actually exist.
- Helm lint and template tests in CI.
- Deployment and rollback instructions.

Do not install another PostgreSQL, Keycloak, ingress controller, Prometheus stack or other shared platform service if the user's environment already provides it, unless explicitly approved.

---

# 34. SRE Ownership and Deployment to the Existing Kubernetes Environment

Assign an SRE responsibility within the delivery effort. The SRE role owns production-readiness, deployment engineering, reliability, observability, capacity and operational documentation.

The SRE must inspect the existing environment and deployment conventions before making changes.

## 34.1 Environment discovery

Using available repository and cluster access, inspect:
- Existing Kubernetes contexts and namespaces.
- GitOps controller and repository structure.
- Ingress controller and DNS conventions.
- TLS and certificate management.
- Secret management integration.
- Container registry.
- PostgreSQL service and backup policy.
- Keycloak endpoint and realm/client setup.
- Talaan endpoint.
- RMS and Data Sharing endpoints.
- Prometheus/Grafana/Alertmanager conventions.
- NetworkPolicy and security standards.
- Existing resource quotas and node scheduling constraints.

Do not assume names, namespaces, domains, credentials or cluster topology. Derive them from the environment's actual configuration and document verified findings.

Do not print secret values or credentials in reports.

## 34.2 Deployment strategy

Prefer GitOps:
1. Build and test the application in CI.
2. Publish immutable images.
3. Update the PLM Helm release configuration in the appropriate GitOps repository or deployment path.
4. Let the existing GitOps controller reconcile the deployment.
5. Verify rollout and application health.
6. Run smoke and integration tests.
7. Record the deployed version and image digest.

If GitOps is not available for this application, use the environment's established deployment mechanism and document why.

Do not use ad-hoc imperative production changes as the permanent deployment process.

## 34.3 SRE readiness

Implement and document:
- Health and readiness endpoints.
- Prometheus metrics.
- OpenTelemetry tracing.
- Structured logs with request and correlation IDs.
- Dashboards for API latency, error rate, throughput, saturation, database health, worker queues, workflow failures, outbox lag and integration status.
- Alertmanager rules for actionable conditions.
- SLO proposals for availability and latency.
- Error-budget approach where appropriate.
- Capacity and resource requests/limits.
- Database connection pool sizing.
- Backup and restore validation.
- Disaster recovery and recovery objectives.
- Rollback and release procedures.
- Runbooks for common failures.
- Integration outage behavior and recovery.
- Certificate and secret rotation procedures.

Never claim the application is production-ready based only on a successful Helm install. Verify application behavior, dependencies, metrics, logs, alerts, backups and recovery procedures.

## 34.4 Deployment safety

- Start with a development or staging namespace if available.
- Never deploy unverified changes directly to production.
- Do not delete or overwrite existing resources that are not owned by PLM.
- Do not modify shared cluster components for PLM convenience.
- Do not reset clusters, delete PVCs, drop databases or modify production secrets.
- Ask for explicit approval before any destructive or production-impacting change.
- If cluster access or credentials are unavailable, prepare the complete Helm/GitOps configuration and provide exact deployment instructions; report deployment as pending, not complete.

---

# 35. Updated Execution Order

Follow this order:

1. Read the PLM specification and inspect the repository.
2. Inspect available GitHub repositories and identify the correct `plm-` repository.
3. Produce the repository assessment and implementation backlog.
4. Define DDD bounded contexts, context map, aggregates and invariants.
5. Define and document the hexagonal dependency architecture.
6. Establish repository conventions, CI and MkDocs.
7. Implement the core project domain and PostgreSQL persistence.
8. Implement application use cases and inbound/outbound ports.
9. Implement adapters for PostgreSQL, Keycloak and Talaan.
10. Implement project APIs and frontend vertical slices.
11. Add governance, membership, finance, RMS and transfer workflows in dependency order.
12. Build and validate the Helm chart.
13. Implement GitHub Actions CI and controlled CD/GitOps.
14. Have the SRE validate deployment, monitoring, alerting, backup and recovery.
15. Deploy to the existing Kubernetes environment through the approved deployment process.
16. Verify the running deployment and update MkDocs with actual operational details.

The system is not complete until the code, tests, GitHub repository, CI/CD, MkDocs documentation, Helm chart and verified Kubernetes deployment are aligned.

