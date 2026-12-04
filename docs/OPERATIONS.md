# Operations status

Procedures are in the site's [Operations](operations/monitoring-and-alerting.md) and
[Deployment](deployment/kubernetes.md) sections. This page records the state of the running environment.

## Environment: n1, namespace `plm` (non-production)

Decided by the owner on 2026-12-04 ([ADR-0011](DECISIONS.md)). LAN/cluster-only; no ingress.

| Component | Managed by | State |
|---|---|---|
| Secrets (DB credentials, API and web secrets, registry pull secret) | Argo CD app `plm-n1-secrets` (SOPS) | Synced, healthy |
| PostgreSQL `plm-db` (CloudNativePG, 1 instance, 5 Gi) | `plm-n1-base` | Healthy |
| Keycloak realm `plm` (clients `plm-web`, `plm-api`) | `plm-n1-keycloak`, `plm-n1-keycloak-secrets` | Imported; discovery document served |
| Talaan service account and test organizations | Seeded once in Talaan | Present; contract test passes |
| PLM API, worker, web | `plm-n1` (chart) | Not deployed yet: waits for the first tagged release |

All Argo CD applications sync manually and one at a time.

## Known operational gaps

- No database backups yet: object storage needs owner approval (BACKLOG OPS-2). Take a `pg_dump`
  before risky releases.
- No SLOs or dashboard yet (BACKLOG OPS-4). Alerts ship with the chart's PrometheusRule.
- OIDC discovery and token validation reach Keycloak through its public hostname, so the API egress
  allows Cloudflare's published IPv4 ranges on port 443.
