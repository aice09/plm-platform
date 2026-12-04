# Disaster recovery

!!! warning "Not implemented yet"
    No disaster recovery plan, recovery objectives, secondary environment or failover procedure exists in the repository. The specification (sections 28 and 34.3) requires them. Recovery objectives are open decisions. see BACKLOG

## What the repository provides

- Stateless API and worker processes. A new pod recovers from the database alone; no local state is kept, except temporary files in `emptyDir` volumes.
- Forward-only migrations applied under an advisory lock, so a new environment can be built from an empty database.
- Container images addressed by digest, and a chart that renders the complete application.
- A transactional outbox. Events that were not delivered remain in the database and are delivered when the worker runs again.

## What is missing

| Need | Status |
|---|---|
| Recovery time objective and recovery point objective | Not set. Decision required. |
| Secondary PostgreSQL location and replication design | Not in repository |
| Failover procedure and its approval | Not written |
| Restore drill schedule and evidence | Not defined |
| Regional outage plan | Not defined (the specification lists multi-region as an open decision) |
| Communication plan and incident owner | Not defined in this repository |

## Recovery order if the primary environment is lost

This order follows from the dependencies. It is an outline; the steps need an owner and an approved plan.

1. Restore or provide PostgreSQL first. PLM has no other state.
2. Restore the Secrets in the new namespace (the database URL, outbox key, Talaan password, web secrets).
3. Restore or confirm the OIDC issuer and Talaan. The API cannot start without the issuer, and project creation depends on the directory.
4. Deploy the chart at the last known-good digests through GitOps. See [GitOps](../deployment/gitops.md).
5. Verify with [Backup and restore](backup-and-restore.md) (verification section).
6. Let the worker drain the outbox, and coordinate with subscribers about duplicates.

## Decisions to record

- Recovery time and recovery point objectives per environment.
- Whether a warm standby database is required, and where.
- Who may declare a disaster and who approves failover (human approval is required for failover under the project's rules).
- How often the restore procedure is exercised.

Record decisions in the decision log (see [Decision log](../DECISIONS.md)).
