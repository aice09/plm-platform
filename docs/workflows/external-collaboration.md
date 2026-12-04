# External collaboration

External collaborators (identity relationship `EXTERNAL` or `RESEARCHER`) can be given project access only through a governed membership with a named internal sponsor, a justification, an expiry and an approval. This workflow is implemented in `services/api/internal/membership`.

## Rules enforced by the code

| Rule | Where it is enforced |
|---|---|
| The role must be marked `external_allowed` in the role catalog. The seeded external role is `external_collaborator`, whose only permission is `project.read`. | `membership/domain.Add` |
| A sponsor is required, must be an active internal user, and must not be the collaborator. | `membership/application.Add` and `membership/domain.Add` |
| A business justification is required. | `membership/domain.Add` |
| An expiry date is required and must be no more than 366 days after the start. | `membership/domain.Add` |
| An approval is required. The request returns `202` and creates a `membership.external_access` approval. | `membership/application.Add` |
| The collaborator must be an active directory user. | `membership/domain.Add` |
| External subjects never see `RESTRICTED` projects. | `authz.Permissions` |
| Access starts when the approval is granted, never earlier than that. | `membership/application.ExecuteApproval` |

## Steps

1. A manager or owner (`members.manage`) calls `POST /v1/projects/{ref}/members` with:

    ```json
    {
      "user_id": "<directory user id>",
      "role": "external_collaborator",
      "sponsor_id": "<active internal user id>",
      "justification": "<business reason>",
      "valid_until": "<RFC 3339 timestamp within 366 days>"
    }
    ```

    The response is `202` with the approval in the `approval` field. No membership exists yet.
2. An approver decides the approval (`POST /v1/approvals/{id}/decision`). Approval creates the membership with `valid_from` set to the approval time or the requested start, whichever is later.
3. The collaborator can read the project (`GET /v1/projects/{ref}`) but cannot list members or read history. They also cannot use the directory search, which is limited to internal users.
4. The membership expiry check runs every minute in the worker. When `valid_until` has passed, the membership becomes `EXPIRED` and a `member_expired` event is written to the journal and the outbox. The topic is `plm.project.member_expired.v1`.
5. Downstream systems that hold grants must revoke access when they receive this event. PLM also owes Data Sharing a notice for each ended external grant and sends it through the Data Sharing port, once an adapter is configured (`PLM_DATA_SHARING_MODE`, see [Integrations](../architecture/integrations.md#data-sharing)). No real Data Sharing adapter exists yet, and RMS is not integrated.
6. When another external grant on the same project is due for revalidation, the expiry job checks it against the authorization rules (role, RESTRICTED, grantee and sponsor status, and the requester's rights). A grant that fails is ended with a `member_revoked` event. Project transfer will run the same check (SHR-1).

## Sequence

```mermaid
sequenceDiagram
    actor Mgr as Manager (members.manage)
    actor Apr as Approver (plm-approver)
    actor Ext as External collaborator
    participant API as PLM API
    participant Worker as PLM worker
    participant Sub as Downstream consumer

    Mgr->>API: POST /v1/projects/{ref}/members (external, sponsor, expiry)
    API-->>Mgr: 202 approval PENDING
    Apr->>API: POST /v1/approvals/{id}/decision approve
    API->>API: create membership (ACTIVE), event member_added
    Ext->>API: GET /v1/projects/{ref}
    API-->>Ext: 200 (project.read)
    Worker->>API: membership expiry check (every minute)
    Worker->>Worker: membership EXPIRED, event member_expired
    Worker->>Sub: POST signed webhook plm.project.member_expired.v1
```

## Failure behaviour

- If the approval is granted after the requested start, access starts at the approval time. It is never granted retroactively.
- If the requested expiry has already passed when the approval is decided, the membership cannot be created. The decision fails and the approval stays `PENDING`.
- Two memberships for the same person and role cannot overlap in time. For internal users the request returns `409`. For external users the check runs when the approval is decided, so the decision fails with `409` and the approval stays `PENDING`.
- Removing a membership (`DELETE /v1/projects/{ref}/members/{id}?reason=...`) ends it immediately with a reason. The row is kept for history.

## Not implemented yet

!!! warning "Not implemented yet"
    Data sharing agreements, classification and legal approvals for external access beyond the approval record. Grant revocation and sponsor revalidation are implemented (SHR-1), but the Data Sharing system itself is not integrated, and agreements are not modelled. see BACKLOG SHR-2 and SHR-4

## Related

- [Approvals](approvals.md)
- [Security](../architecture/security.md)
