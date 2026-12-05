# PLM Helm chart

Chart `plm` deploys three components of the PLM platform:

| Component | Image | Port(s) | Notes |
|---|---|---|---|
| `api` | `ghcr.io/aice09/plm-api` (`plm serve`) | 8080 HTTP, 9090 admin (`/livez`, `/readyz`, `/metrics`) | Service `<release>-api` |
| `worker` | `ghcr.io/aice09/plm-api` (`plm worker`) | 9090 admin | No Service; PodMonitor scrapes it |
| `web` | `ghcr.io/aice09/plm-web` (Next.js standalone) | 3000, health `GET /api/health` | Service `<release>-web` |
| migration | same as `api` (`plm migrate`) | none | Helm/Argo pre-install/pre-upgrade hook Job |

The chart does **not** install PostgreSQL, Keycloak, Talaan, RMS, the ingress controller, Prometheus, or any Secret.

## Prerequisites (must exist in the release namespace)

- Image pull secret `ghcr-pull` (name is configurable through `imagePullSecrets`). Its value is never stored in this repo.
- Secret `plm-api-secrets` with keys `database-url` (`PLM_DATABASE_URL`), `outbox-signing-secret` (`PLM_OUTBOX_SIGNING_SECRET`) and `talaan-password` (`PLM_TALAAN_PASSWORD`, read only when `talaan.mode=http`).
- Optional keys in `plm-api-secrets`, wired to the api and worker only when set: `secrets.api.keys.secretsKey` (`PLM_SECRETS_KEY`, `<keyid>:<base64 of 32 bytes>`) and `secrets.api.keys.secretsKeyPrevious` (`PLM_SECRETS_KEY_PREVIOUS`, during a rotation only). Set the first before a directory source of mode `ldap` is stored: the bind password is encrypted under it, and the api and worker refuse to start when it cannot be opened (ADR-0021). Back up this key in its own Secret; a database dump alone cannot recover the password.
- Secret `plm-web-secrets` with keys `auth-secret` (`AUTH_SECRET`) and `keycloak-secret` (`AUTH_KEYCLOAK_SECRET`).
- Secret names and keys are configurable under `secrets.api` and `secrets.web`. Create the secrets with the platform's secret mechanism (External Secrets, sealed secrets or manual), not in Git.
- PostgreSQL reachable from the namespace (CloudNativePG cluster in the target environment). Its connection string goes in `database-url`.
- Optional: ConfigMap with key `ca.crt` for the Talaan CA (`talaan.caConfigMap`).
- kube-prometheus-stack, if `monitoring.*` is enabled. Set `monitoring.labels` to match the Prometheus `serviceMonitorSelector` and `ruleSelector`.

## Security posture

- Every pod: non-root (uid/gid 65532), `seccompProfile: RuntimeDefault`, `readOnlyRootFilesystem`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `privileged: false`.
- Writable paths are `emptyDir` mounts only (`/tmp`, and `/app/.next/cache` for web).
- `automountServiceAccountToken: false` on the ServiceAccount and every pod. The chart grants no RBAC.
- Images are referenced by digest when `<component>.image.digest` is set. The `latest` tag is rejected at render time.
- NetworkPolicy is enabled by default. Each component gets its own policy:
  - `api`: ingress from web pods and from `networkPolicy.ingress.api` peers on 8080, and from the monitoring namespace on 9090.
  - `worker`: ingress from the monitoring namespace on 9090.
  - `web`: ingress from `networkPolicy.ingress.web` peers on 3000.
  - Egress: DNS always, plus each destination in `networkPolicy.egress.*` once its `to` peers are set. A destination with an empty `to` renders no rule, so the default is no external egress.
- Kubelet probe traffic is handled differently by each CNI. Verify that startup, liveness and readiness probes still pass after the policies are applied.

## Ingress (disabled by default)

`ingress.enabled` renders only Emissary `Mapping` resources (`getambassador.io/v3alpha1`) for `web` (`webPrefix`) and `api` (`apiPrefix`), with `hostname: ingress.host`. The chart never renders an Emissary `Host`. The Host (hostname, TLS, ACME) must already exist and is managed outside this chart. Keep ingress disabled for the cluster/LAN-only initial deployment.

`web.lan.enabled` gives LAN access without any gateway: a LoadBalancer Service on 443 sends traffic to an nginx sidecar (pinned by digest). The sidecar terminates TLS with a cert-manager Certificate and proxies to the web container. Set `web.publicUrl` to the same URL, and add `<url>/api/auth/callback/keycloak` and the origin to the Keycloak client. nginx loads the certificate at start, so a renewed certificate takes effect after the next pod restart (`renewBefore` defaults to 30 days). See `ci/lan-values.yaml`.

## Migrations

`migration.enabled` renders a Job that runs `plm migrate` as:

- Helm hook: `pre-install,pre-upgrade`, weight `-5`.
- Argo CD: `argocd.argoproj.io/hook: PreSync`.

The application applies pending embedded migrations under a Postgres advisory lock and exits 0. Reruns are safe. The hook-delete-policy only removes the previous Job object. It never drops or alters data.

Migrations are forward-only. Rolling back the chart does not roll back the schema. See the rollback section below.

## Image and release flow (GitOps)

1. CI (`.github/workflows/ci.yml`) must pass on the commit.
2. Release (`.github/workflows/release.yml`, on tag `v*` or push to `main`) builds and pushes `ghcr.io/aice09/plm-api` and `ghcr.io/aice09/plm-web` tagged with the commit SHA, and with the version on tags. `latest` is never pushed. Each image is cosign-signed (keyless) by digest.
3. The release also packages this chart and pushes it to `oci://ghcr.io/aice09/charts` (artifact `plm`, cosign-signed). The chart version is the `Chart.yaml` version for tags (the tag must match `version` and `appVersion`), or `<version>-main.<shortsha>` for `main`. The chart does not bake in image digests. The release job summary lists them.
4. CD is GitOps. A human or the coordinator copies the digests from the release summary into `api.image.digest`, `worker.image.digest` and `web.image.digest` in the infra repository, and records the chart version. Argo CD (manual sync) reconciles. No cluster credentials are stored in this repository.

Record per deployment: git commit, image digests, chart version, and the Argo sync result.

## Install / upgrade (through Argo CD)

Configure an Argo CD Application that points at the chart (OCI `ghcr.io/aice09/charts/plm` or the path in the infra repository) and uses the environment's values file. Sync manually. Example values:

```yaml
api:
  image:
    digest: sha256:<64-hex>
worker:
  image:
    digest: sha256:<64-hex>
web:
  image:
    digest: sha256:<64-hex>
ingress:
  enabled: false
talaan:
  mode: http
  url: https://<talaan-endpoint>
```

Direct Helm (for a non-GitOps lab only): `helm upgrade --install plm oci://ghcr.io/aice09/charts/plm --version <v> -n <ns> -f <env-values.yaml>`.

## Rollback

1. Application rollback: revert the digest bump in the infra repository, then sync Argo CD. Or run `helm rollback plm <revision>` if Helm manages the release. Pods roll back to the previous immutable image.
2. Schema: migrations are not reversed automatically. If a migration must be undone, restore from backup (see the operations docs) or ship a forward-fix migration. Do not drop data as part of a rollback without explicit approval.
3. Before any production rollback, confirm the previous image is compatible with the current schema.

## Configuration reference (selected)

| Key | Default | Purpose |
|---|---|---|
| `image.registry` | `ghcr.io` | Registry for all components |
| `<component>.image.digest` | `""` | Immutable digest; overrides tag |
| `<component>.image.tag` | `""` (appVersion) | Tag fallback; `latest` rejected |
| `api/worker/web.replicas` | `1` | PDB rendered when `> 1` |
| `talaan.mode` | `http` | `mock` only with `talaan.allowMocks: true` (local development) |
| `talaan.url` | `""` | Must be `https://` (the API refuses `http://` unless `talaan.allowMocks: true`) |
| `oidc.issuer`, `oidc.audience`, `oidc.talaanClaim` | `""` | JWT validation settings for the API |
| `oidc.authorizedParties` | `""` | Client ids allowed as token `azp`; empty uses `web.keycloak.clientId`. The API refuses to start without one |
| `outbox.webhookUrls` | `[]` | Joined with commas into `PLM_OUTBOX_WEBHOOK_URLS` |
| `worker.directorySyncInterval` | `10m` | Directory sync interval (`PLM_DIRECTORY_SYNC_INTERVAL`), whole minutes from 1 to 15 (ADR-0021) |
| `worker.directorySyncMaxRemovedPercent` | `50` | Most of the active users one sync run may deactivate, in percent (`PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT`); up to 5 users may always be removed, but never every active user below 100 |
| `networkPolicy.egress.*.to` | `[]` | External destinations (the default blocks them) |
| `monitoring.labels` | `release: kube-prometheus-stack` | Must match Prometheus selectors |
| `monitoring.alerts.*` | see values | Alert thresholds |
| `monitoring.slo.*` | 99.5 % availability, 95 % of reads under 0.25 s | SLO recording rules and burn-rate alerts |
| `monitoring.dashboard.enabled` | `true` | Grafana dashboard ConfigMap |
| `monitoring.dashboard.namespace` | release namespace | A namespace the Grafana sidecar watches |
| `monitoring.dashboard.labels` | `grafana_dashboard: "1"` | Sidecar label |
| `monitoring.dashboard.folder` | `PLM` | `grafana_folder` annotation |

Assumed application contract (confirm with the application owner): `PLM_OUTBOX_WEBHOOK_URLS` is comma-separated, `PLM_TALAAN_CA_FILE` points to a PEM file, and the admin server serves `/livez`, `/readyz`, `/metrics` on the admin port.

## Validation

- `helm lint deploy/helm/plm`
- `helm template plm deploy/helm/plm --kube-version 1.36.0 -f deploy/helm/plm/ci/<file>.yaml`, one per file in `ci/`
- kubeconform with `-strict -ignore-missing-schemas -kubernetes-version 1.36.0` (CRDs for Prometheus Operator and Emissary are not validated)
- All run in CI (`helm` job).
