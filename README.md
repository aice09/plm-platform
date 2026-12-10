# PLM platform

PLM is a project lifecycle management service. It records projects, their owners and members, their lifecycle states, the governance approvals that gate changes, and an append-only journal of every change. Department and user data come from the Talaan directory. Identity comes from an OpenID Connect provider (Keycloak in the reference setup).

The project is pre-1.0. The API surface and the chart are still changing. The documentation describes what the code does today; features that are specified but not built are marked "Not implemented yet" and listed in [BACKLOG](docs/BACKLOG.md).

## Repository layout

| Path | Contents |
|---|---|
| `services/api/` | Go service (`plm serve`, `plm worker`, `plm migrate`, `plm version`), its SQL migrations in `migrations/` and its tests |
| `services/api/internal/` | Application code, organized by bounded context, with ports and adapters |
| `apps/web/` | Next.js web frontend (pages, components, Dockerfile) |
| `deploy/helm/plm/` | Helm chart for the API, worker, web frontend, migration Job and monitoring resources |
| `docs/` | Documentation site (MkDocs Material) and project documents |
| `.github/workflows/` | CI (`ci.yml`) and release (`release.yml`) workflows |
| `mkdocs.yml`, `requirements-docs.txt` | Documentation site configuration and pinned build dependencies |

## Quick start

1. Check the tools and versions in [Prerequisites](docs/getting-started/prerequisites.md).
2. Follow [Local development](docs/getting-started/local-development.md) to run the API against a local PostgreSQL database.
3. Read [Configuration](docs/getting-started/configuration.md) before you change any `PLM_*` variable.

## Where to go next

- Documentation site: https://aice09.github.io/plm-platform/
- Architecture: [Overview](docs/architecture/overview.md), [Data model](docs/architecture/data-model.md), [Security](docs/architecture/security.md)
- Product: [Requirements](docs/product/requirements.md), [Lifecycle](docs/product/lifecycle.md), [Glossary](docs/product/domain-glossary.md)
- API: [Overview](docs/api/overview.md)
- Deployment: [Helm chart](docs/deployment/helm.md), [GitOps](docs/deployment/gitops.md), [Rollback](docs/deployment/rollback.md)
- Operations: [Monitoring and alerting](docs/operations/monitoring-and-alerting.md), [Troubleshooting](docs/operations/troubleshooting.md), [Backup and restore](docs/operations/backup-and-restore.md), [Disaster recovery](docs/operations/disaster-recovery.md)
- Runbooks: [Outbox backlog](docs/operations/runbooks/outbox-backlog.md), [Directory drift](docs/operations/runbooks/directory-drift.md), [Migration failure](docs/operations/runbooks/migration-failure.md), [Approval stuck](docs/operations/runbooks/approval-stuck.md)
- Contributing: [Contributing](CONTRIBUTING.md), [Security reporting](SECURITY.md)

## Status and limits

Several parts of the specification are not implemented, including project transfer, budgets, lineage, sharing, and correction events. Each is marked in the documentation with a "Not implemented yet" note. The CI jobs for the web frontend and the OpenAPI lint have not been run in this documentation pass.
