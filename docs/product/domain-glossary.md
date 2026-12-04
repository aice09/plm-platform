# Domain glossary

Terms as the platform uses them. Where the code name differs from the business term, the code name is given.

| Term | Meaning in PLM |
|---|---|
| Project | The aggregate root. Identified by an immutable UUID and a human-readable code. Never deleted. |
| Project code | Format `PREFIX-YYYY-NNNN` (for example `PRJ-2026-0001`), generated from a counter. Codes are never reused. |
| Origin (provenance) | The immutable facts captured at initiation. Only the first approval reference is filled in later. |
| Initiator | The internal user who created the project. Stored as `origin.initiator_id`. The initiator holds no project role by default. |
| Sponsor | Person accountable for sponsorship or funding. Holds the `sponsor` responsibility and the `sponsor` project role. |
| Original owner | The organization that owned the project at initiation (`original_owner_org_id`). |
| Owner organization | The organization that currently owns the project (`owner_organization_id`). One per project. |
| Primary department | The department that is primary for the project (`primary_department_id`). One per project. Must belong to the owner organization. |
| Participating department | A department that takes part in the project. The schema exists; no API writes it yet. |
| Manager | The person who manages delivery (`manager_id`, responsibility `manager`). Handover keeps the previous holder in `original_manager_id`. |
| Technical lead | The person accountable for technical direction (`technical_lead_id`). |
| Responsibility | One of `sponsor`, `manager` or `technical_lead`, held directly on the project record. Changed through the responsibilities endpoint. |
| Project role | A configurable role from the role catalog (for example `owner`, `manager`, `contributor`, `external_collaborator`). Held through a membership. |
| Role catalog | The `project_roles` table. Each role lists permissions and whether external users may hold it. Eleven roles are seeded. |
| Membership | One person holding one project role for an effective period. Ends by removal or expiry; rows are never deleted. |
| Effective period | The interval from `valid_from` to `valid_until` or removal. Used for historical queries. |
| External collaborator | A user whose relationship is `EXTERNAL` or `RESEARCHER`. Needs a sponsor, justification, expiry and approval. |
| Relationship | The identity relationship category from the directory: `INTERNAL`, `EXTERNAL` or `RESEARCHER`. Context for authorization, never a decision on its own. |
| Permission | An action string such as `project.read`, `members.manage` or `project.lifecycle`, granted through roles. |
| Classification | Data classification of a project: `PUBLIC`, `INTERNAL`, `CONFIDENTIAL` or `RESTRICTED`. External subjects never see `RESTRICTED` projects. |
| Lifecycle state | One of the statuses in [Lifecycle](lifecycle.md). |
| Lifecycle action | A named command (for example `submit`, `activate`, `suspend`) that moves between states. |
| Approval | A recorded decision request (`PENDING`, `APPROVED`, `REJECTED`, `CANCELLED`, `EXECUTED`). Approved changes are applied in the same transaction as the decision. |
| Approval kind | The governed change an approval covers, for example `project.approval`, `project.close` or `membership.external_access`. |
| Approver | A user holding the platform realm role `plm-approver`. Not a project role. |
| Separation of duties | The rule that the initiator, the requester of a change, and the reviewer of a proposal cannot decide that same item. |
| Governance freeze | A dispute block set with the freeze endpoint. Blocks sensitive changes; hold and suspend stay allowed. Lifting it needs an approval. |
| Journal (event log) | The append-only `project_events` table. Each row is hash-chained to the previous row of the same project. |
| Snapshot | The project state stored with a project event. Used by point-in-time reads. |
| Outbox | The `outbox` table. Each journal event has one outbox row, written in the same transaction. |
| Webhook delivery | At-least-once HTTP delivery of outbox rows to subscribers. Consumers deduplicate by event ID. |
| Directory drift | A project's department reference that is missing from the directory or belongs to a different organization. Recorded, never auto-corrected. |
| Talaan | The external authoritative directory of people, organizations and departments. |
| Keycloak | The external identity provider that issues access tokens. PLM validates them. |
| Idempotency key | A client-supplied `Idempotency-Key` header. A repeated POST with the same key and body replays the stored response. |
| Correlation ID | A request identifier carried in the `X-Correlation-ID` header, returned in errors and written to logs and events. |
| Spec | The [product specification](../PLM_Project_Requirements_and_Architecture.md). |
| RMS | Resource Management System. External system for quotas and provisioning. Not integrated yet. |
| PTR | Project Transfer Request, as defined in the specification. Not implemented yet. |
| SoD | Separation of duties. |
| ABAC | Attribute-based access control. Rules that depend on project state, classification or subject attributes. |
| RBAC | Role-based access control. Permissions granted by project roles. |
| OIDC | OpenID Connect. The protocol used between Keycloak and the API. |
| JWKS | The JSON Web Key Set that the issuer publishes for token signature checks. |
| OTLP | OpenTelemetry Protocol, used for trace export. |
