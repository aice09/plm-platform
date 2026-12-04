# Project transfer

!!! warning "Not implemented yet"
    Project transfer is specified in section 11 of the specification. The repository has no transfer request model, no transfer endpoints, no approval matrix for transfers, no resource disposition and no reconciliation with RMS or Data Sharing. The Data Sharing revalidation entry point (`RevalidateProject`) exists for the transfer executor to call (SHR-1); transfer itself is not built. see BACKLOG

## What exists today

- `Project.TransferOwnership` in `services/api/internal/project/domain/project.go` changes the owning organization and primary department. It requires an approval reference and a transfer request identifier, and it records an `owner_changed` event. It keeps the original owner in provenance.
- The persistence layer closes the current ownership period and opens a new one when the owner or primary department changes (`project_ownership_history`). The `transfer_request_id` column exists but is always empty today.
- No code calls `TransferOwnership`. The change cannot be requested or approved through the API.

Do not use the ownership fields as a substitute for a transfer. The API refuses direct changes to `owner_organization_id` and `primary_department_id` (unknown fields return `422`).

## Planned flow (from specification section 11.3)

The following sequence describes the planned workflow. It is not implemented. Steps and states are from the specification.

```mermaid
sequenceDiagram
    actor Req as Requestor
    actor CO as Current owner
    actor RO as Receiving owner
    actor Fin as Finance
    actor Sec as Security and data governance
    participant API as PLM (planned)
    participant RMS as RMS (planned)

    Req->>API: create transfer request (DRAFT)
    Req->>API: submit (SUBMITTED, VALIDATING)
    API->>API: impact assessment (IMPACT_ASSESSMENT)
    CO->>API: approve (PENDING_CURRENT_OWNER_APPROVAL)
    RO->>API: accept (PENDING_RECEIVING_OWNER_ACCEPTANCE)
    Fin->>API: approve budget and cost centers (PENDING_FINANCE_APPROVAL)
    API->>RMS: validate resources (PENDING_RMS_VALIDATION)
    Sec->>API: approve data and sharing (PENDING_SECURITY_DATA_GOVERNANCE)
    API->>API: APPROVED, SCHEDULED
    API->>RMS: execute resource dispositions (EXECUTING)
    API->>API: reconcile (RECONCILING), then COMPLETED
```

## Requirements the implementation must meet

These come from the specification and apply when the feature is built:

- A transfer is never a direct update of the owner. It goes through the approval matrix in section 11.6.
- Each resource is assigned a disposition (`TRANSFER`, `RETAIN` or `DECOMMISSION`). Nothing transfers automatically.
- A transfer is not `COMPLETED` until required downstream systems confirm the expected state or an approved exception is recorded.
- Execution is durable, idempotent and correlated, with retries, timeouts and manual recovery.
- A rejected transfer must leave the owner unchanged (acceptance scenario 8).

## Related

- [Budget change](budget-change.md)
- [Approvals](approvals.md)
- [Bounded contexts](../architecture/bounded-contexts.md)
