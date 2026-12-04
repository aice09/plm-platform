# Context map

The diagram shows the relationships between PLM and the systems around it, as they are implemented. Dashed boxes are planned integrations that have no code.

```mermaid
flowchart LR
    subgraph plm["PLM (single deployable)"]
        proj["Project lifecycle"]
        mem["Membership and roles"]
        gov["Governance and approvals"]
        orgref["Organization references"]
        idn["Identity mapping"]
        outb["Outbox and webhooks"]
    end

    talaan["Talaan (directory)"]
    keycloak["Keycloak (OIDC)"]
    subs["Webhook subscribers"]
    rms["RMS"]
    ds["Data Sharing"]
    mlp["MLP"]

    talaan -- "read-only search API (anticorruption layer in orgref)" --> orgref
    talaan -- "user lookups" --> idn
    keycloak -- "OIDC tokens and keys" --> idn
    outb -- "signed events (published language)" --> subs
    proj --> outb
    mem --> outb
    gov --> outb
    plm -. "planned" .-> rms
    plm -. "planned" .-> ds
    subs -. "planned consumers" .-> mlp
```

## Relationship types

| Pair | Pattern in code | Description |
|---|---|---|
| Talaan to PLM | Anticorruption layer | `organization/adapters/talaan` maps raw directory entries to `organization.User`, `Organization` and `Department`. Attribute names and the `employeeType` fallback never leak into the domain. |
| Keycloak to PLM | Adapter | `identity/adapters/oidc` verifies tokens and produces `identity.Subject`. The Keycloak subject is mapped once to a Talaan user ID and remembered in `identity_links`. |
| PLM to subscribers | Published language | Events use a CloudEvents-style envelope with `specversion` `1.0`, the topic `plm.project.<type>.v1`, and the event ID for deduplication. See [Integrations](integrations.md). |
| Within PLM | Shared kernel | The `kernel` package defines identifiers, errors, actor and event types. Contexts do not import each other's adapters. |
| Project to Membership and Governance | Application-level calls | The project service calls the governance service to open approvals. Governance calls back into project and membership services through `Executor` and `ProjectFacts`. |

## Planned relationships

| Partner | Intended responsibility | Status |
|---|---|---|
| RMS | Resource requests, quota validation, allocation status | Port and in-memory mock only; no real RMS adapter (ADR-0016). See [Resource management](rms.md). |
| Data Sharing | Sharing grants, expiry and revocation | Port and fake exist; no real adapter. External grants are revalidated on expiry and (TRF-1) transfer, and each ended grant owes a notice (SHR-1, [Integrations](integrations.md#data-sharing)). see BACKLOG SHR-2 |
| MLP | Consumes approved projects and resources | Not implemented. see BACKLOG |

## Related

- [Integrations](integrations.md)
- [Security](security.md)
