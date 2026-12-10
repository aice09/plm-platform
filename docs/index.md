# PLM Platform

The PLM platform is the system of record for **project identity, lifecycle, ownership, membership, governance, provenance and project history**. It is an API service written in Go with a PostgreSQL database, a background worker and a Helm chart for Kubernetes.

PLM does not own organizational identity (Talaan), authentication (Keycloak), resource provisioning (RMS) or storage. It references those systems through stable identifiers. See [Overview](architecture/overview.md).

Documentation site: https://aice09.github.io/plm-platform/

## What works today

The implementation covers the first vertical slices of the specification:

- Project initiation with immutable provenance and generated `PREFIX-YYYY-NNNN` codes.
- A lifecycle state machine with governed transitions (approval required for proposals, reinstatement, closure and reopening).
- Project memberships with effective dates, configurable roles and governed external collaborator access.
- Responsibility handover (sponsor, manager, technical lead) with the original holder kept in provenance.
- A hash-chained, append-only event journal, point-in-time reads and an integrity check.
- A transactional outbox delivered as signed webhooks.
- Directory reconciliation that records department drift without rewriting ownership.

Not implemented yet: finance and budgets, a real RMS adapter and resource approval (the port and mock exist, see [Resource management](architecture/rms.md)), project transfer, a real data sharing adapter (the port, its fake and external grant revalidation exist, see [Integrations](architecture/integrations.md#data-sharing)), a durable workflow engine, and the multi-step approval matrix. Each page that depends on these carries a "Not implemented yet" notice.

## Read by role

| If you are | Start with |
|---|---|
| Developer setting up a workstation | [Prerequisites](getting-started/prerequisites.md), then [Local development](getting-started/local-development.md) |
| Product or domain owner | [Requirements](product/requirements.md), [Lifecycle](product/lifecycle.md), [Acceptance criteria](product/acceptance-criteria.md) |
| Architect | [Architecture overview](architecture/overview.md), [Bounded contexts](architecture/bounded-contexts.md) |
| API consumer | [API overview](api/overview.md) |
| Deployment engineer | [Helm chart](deployment/helm.md), [Configuration and secrets](deployment/configuration-and-secrets.md) |
| Operator on call | [Troubleshooting](operations/troubleshooting.md), [Runbooks](operations/runbooks/outbox-backlog.md) |

## Conventions used in these pages

- Commands, paths and configuration names are copied from the repository. If a statement could not be checked against the code it is listed as unverified in the project status pages.
- Hostnames are placeholders: `plm.example.org`, `keycloak.example.org` and `talaan.example.org`.
- Admonitions marked **Not implemented yet** describe specified behaviour that the code does not provide. Their backlog reference is a placeholder ("see BACKLOG").
