# Product requirements

The authoritative baseline is the [specification](../PLM_Project_Requirements_and_Architecture.md). This page summarises what the specification requires and what the repository implements today. It is a status view, not a replacement for the specification.

## Purpose

PLM provides one trusted record for each project: its identity, provenance, current owner, participants, responsibilities, lifecycle, governance decisions and history. PLM is not the identity directory, the authentication provider, a resource provisioner or the accounting ledger.

## Scope by module

| Module (spec section 15) | Status | What exists in the code |
|---|---|---|
| Dashboard | Not implemented yet | No aggregate or dashboard endpoints. see BACKLOG |
| Projects | Partially implemented | Create, read, list with filters, detail update, lifecycle actions. The web frontend in `apps/web` is not described here. |
| Organizations and departments | Partially implemented | Read-only directory endpoints for organizations, departments and users. No affected-project view. |
| Membership and roles | Implemented | Add, list (including historical view), remove, role catalog. Member PATCH is not implemented. |
| Departments and participation | Partially implemented | Join and leave, list. Cross-organization joins need a `participation.cross_org` approval. No budget or resource effects. see BACKLOG |
| Finance | Partially implemented | Budgets with original and revised versions (governed change requests) and effective-dated cost allocations by cost center. Actuals, commitments and forecasts are not implemented (FIN-3). No web UI. see BACKLOG |
| Resources | Not implemented yet | No RMS integration. see BACKLOG |
| Governance | Partially implemented | Proposal approvals, change requests, responsibility handover, governance freeze. Transfer requests are not implemented. |
| Audit and history | Implemented | Journal per project, event lookup, point-in-time state, integrity check. Export is not implemented. |
| Project lineage | Partially implemented | Split, merge and spin-off as governed change requests, an append-only lineage record, and `GET /v1/projects/{ref}/lineage`. Members, budgets, resources and grants are not moved. see BACKLOG |
| Administration | Partially implemented | Approval policies, configurable roles, classification and project type catalogs, and organization owners are administered through the API. The web Administration area (`/admin`, plm-admin only) covers approval policies (view and edit), roles (create, edit, delete), organization owners (set and clear) and a read-only catalogs page. The directory source and sync screens and the Operations page are not implemented. |

## Functional requirements the code satisfies today

- A project is created in `DRAFT` with an immutable provenance record (initiator, initiator organization and department, sponsor, original owner, original primary department, original manager, objective, justification, initial classification and optional original budget).
- Lifecycle changes go through named actions. Clients cannot patch `status`, `owner_organization_id` or `primary_department_id`. Unknown fields are refused.
- Approval is required for proposals, reinstatement, closure, reopening and primary department changes.
- Initiators, approvers and requesters cannot decide their own approvals (separation of duties).
- External collaborators need a named internal sponsor, a justification, an expiry no more than 366 days after the start, and an approval.
- Department membership does not grant project access.

## Requirements not yet met

- Transfer of ownership through a governed, multi-step workflow with resource disposition (spec sections 11.2 to 11.7). The domain can record an ownership change, but no workflow calls it. see BACKLOG
- Budgets, cost allocations and budget change requests (spec section 9). see BACKLOG
- Resource requests and RMS reconciliation (spec sections 10 and 18.3). see BACKLOG
- Moving members, budgets, resources, grants and obligations in a split or merge (spec section 12 gives no rule), and whether the closure checklist applies to them. see BACKLOG LIN-2 and LIN-3
- Correction and reversal events (spec section 14.3). The schema has a `correction_of` column, but no code writes it. see BACKLOG
- Multi-step approval policies per change type (spec section 11.6). Each approval kind currently needs one decision by a `plm-approver`. The code comment in the approval service refers to this as GOV-2. see BACKLOG
- A real Data Sharing adapter, and revalidation of agreements and classification. External grant revalidation and the Data Sharing port exist (SHR-1). Spec sections 4.4, 11.5 and 18.4. see BACKLOG SHR-2 and SHR-4
- Durable workflow engine (spec section 19.4). The current design uses PostgreSQL tables and the outbox only. see BACKLOG

## Related pages

- [Domain glossary](domain-glossary.md)
- [Lifecycle](lifecycle.md)
- [Acceptance criteria](acceptance-criteria.md)
- [Architecture overview](../architecture/overview.md)
