# Operations status

Procedures are in the site's [Operations](operations/monitoring-and-alerting.md) and
[Deployment](deployment/kubernetes.md) sections. This page records the state of the running environment.

## Environment: n1, namespace `plm` (non-production)

Decided by the owner on 2026-12-04 ([ADR-0011](DECISIONS.md)). LAN-only: the web UI is at **`https://10.20.20.228`**
(certificate from the `phlopentech-ca` cluster CA, which browsers must trust). No public ingress or tunnel.

| Component | Managed by | State (verified 2026-12-05) |
|---|---|---|
| Secrets (DB credentials, API and web secrets, registry pull secret) | Argo CD app `plm-n1-secrets` (SOPS) | Synced, healthy |
| PostgreSQL `plm-db` (CloudNativePG, 1 instance, 5 Gi) | `plm-n1-base` | Healthy; migrations 0001–0003 applied |
| Keycloak realm `plm` (clients `plm-web`, `plm-api`, `plm-smoke`) | `plm-n1-keycloak`, `plm-n1-keycloak-secrets` | Imported; `plm-web` accepts the LAN redirect URI |
| Talaan service account and test organizations | Seeded once in Talaan | Present; live lookups from the API work |
| PLM API, worker, web **v0.2.0** (api/worker `sha256:4fc62d1a…`, web `sha256:b7876077…`) | `plm-n1` (chart vendored at the tag, images by digest) | Synced, healthy (deployed 2026-12-05) |
| SLO rules and Grafana dashboard "PLM" | `plm-n1` (PrometheusRule; dashboard ConfigMap in namespace `prometheus`) | 4 `plm.*` rule groups, 11 alerts loaded; dashboard in Grafana folder PLM |

Verified in the running environment:

- `/livez` and `/readyz` on api and worker answer `ok`/`ready`.
- The API rejects missing and forged tokens (`401`). It accepts a real token from realm `plm`
  (signature, issuer, audience `plm-api`) and performs a live Talaan lookup.
- From the LAN, `https://10.20.20.228` presents a certificate that verifies against `phlopentech-ca`. It serves
  `/api/health` and redirects to `/signin`. Signing in sends the browser to Keycloak (client `plm-web`, PKCE
  S256, redirect URI `https://10.20.20.228/api/auth/callback/keycloak`), which shows the "Sign in to PLM" form (v0.2.0).
- Prometheus scrapes api, worker and database; the `PLM*` alert rules (11 from v0.2.0, with the SLO burn-rate
  alerts) are loaded; request metrics count the smoke requests.
- Traces reach Tempo through Alloy over TLS (`otel.caConfigMap`, chart 0.1.2).

Not verified: a person signing in and working with projects (no PLM users in Talaan yet). The same flows
run in CI's integration tests against PostgreSQL.

All Argo CD applications sync manually and one at a time. The operations runbook is `plm/RUNBOOK.md` in the
infrastructure repository.

## Known operational gaps

- No database backups yet: object storage needs owner approval (BACKLOG OPS-2). Take a `pg_dump`
  before risky releases.
- OIDC discovery and token validation reach Keycloak through its public hostname, so the API egress
  allows Cloudflare's published IPv4 ranges on port 443.
- **Images are imported, not pulled.** The cluster's pull token cannot read these GHCR packages, so the
  released images (same digests) are imported into one control-plane node with the `Export release
  images` workflow, and the PLM pods are pinned there. Alloy collects logs on workers only, so PLM logs
  are not in Loki yet; use `kubectl logs`. Ends when a pull token with `read:packages` exists (BACKLOG OPS-6).
- No PLM users exist in Talaan yet, so nobody can sign in (BACKLOG OPS-7).
