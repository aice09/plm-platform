# Helm chart

The chart is in `deploy/helm/plm`. It is named `plm`, version `0.11.1`, with application version `0.11.1`. It deploys the API, the worker, the web frontend and the migration Job. It does not deploy PostgreSQL, Keycloak, Talaan, RMS, an ingress controller, Prometheus or any Secret. See [Kubernetes](kubernetes.md) for the resources.

## Files

| File | Purpose |
|---|---|
| `Chart.yaml` | Chart metadata. `kubeVersion` is `>=1.30.0-0`. |
| `values.yaml` | Defaults. Comments explain each block. |
| `values.schema.json` | JSON Schema validation for values (required keys, enumerations such as `talaan.mode` = `http` or `mock`, and `logLevel`). |
| `templates/` | Rendered resources. Helpers are in `_helpers.tpl`. |
| `ci/minimal-values.yaml`, `ci/ha-values.yaml`, `ci/ingress-values.yaml`, `ci/lan-values.yaml` | Values files used by the CI render checks |
| `README.md` | Chart reference (see the note at the end of this page) |

## Key values

| Key | Default | Purpose |
|---|---|---|
| `image.registry` | `ghcr.io` | Registry for all components |
| `image.pullPolicy` | `IfNotPresent` | Pull policy |
| `imagePullSecrets` | `[{name: ghcr-pull}]` | Existing pull secret names |
| `app.logLevel` | `info` | Rendered as `PLM_LOG_LEVEL` |
| `app.projectCodePrefix` | `PRJ` | Rendered as `PLM_PROJECT_CODE_PREFIX` |
| `oidc.issuer`, `oidc.audience`, `oidc.talaanClaim` | empty, empty, empty | Rendered as `PLM_OIDC_ISSUER`, `PLM_OIDC_AUDIENCE` (empty falls back to `plm-api` in the application), `PLM_OIDC_TALAAN_CLAIM` |
| `oidc.caConfigMap` | empty | ConfigMap with the issuer's CA under `ca.crt`, for an issuer that is not publicly trusted. Mounted at `/etc/plm/oidc` on the API and the web; rendered as `PLM_OIDC_CA_FILE` (API) and `NODE_EXTRA_CA_CERTS` (web) |
| `oidc.authorizedParties` | empty | Rendered as `PLM_OIDC_AUTHORIZED_PARTIES`; empty falls back to `web.keycloak.clientId`. The token `azp` must be in this list |
| `talaan.mode` | `http` | `http` or `mock`. The server refuses `mock` unless `talaan.allowMocks` is `true`. |
| `talaan.allowMocks` | `false` | Rendered as `PLM_ALLOW_MOCKS` |
| `talaan.url`, `talaan.username`, `talaan.baseDN` | empty | Rendered as `PLM_TALAAN_URL`, `PLM_TALAAN_USERNAME`, `PLM_TALAAN_BASE_DN` |
| `talaan.caConfigMap` | empty | When set, the ConfigMap is mounted at `/etc/plm/talaan` and `PLM_TALAAN_CA_FILE` is set to `/etc/plm/talaan/ca.crt` |
| `outbox.webhookUrls` | `[]` | Joined with commas into `PLM_OUTBOX_WEBHOOK_URLS` |
| `otel.endpoint` | empty | Rendered as `OTEL_EXPORTER_OTLP_ENDPOINT` when set |
| `otel.caConfigMap` | empty | ConfigMap with the collector CA under `ca.crt`; mounted at `/etc/plm/otel` and rendered as `OTEL_EXPORTER_OTLP_CERTIFICATE`. Needed for an `https` collector |
| `secrets.api.existingSecret`, `secrets.api.keys.*` | `plm-api-secrets`; `database-url`, `outbox-signing-secret`, `talaan-password` | Secret name and keys for the API, worker and migration |
| `secrets.web.existingSecret`, `secrets.web.keys.*` | `plm-web-secrets`; `auth-secret`, `keycloak-secret` | Secret name and keys for web |
| `api.image`, `worker.image`, `web.image` | repository and `tag` or `digest` | Image reference. A `digest` overrides `tag`. The tag defaults to the chart's `appVersion`. `latest` is rejected at render time. |
| `api.replicas`, `worker.replicas`, `web.replicas` | `1` | Replica counts |
| `api.port`, `api.adminPort`, `worker.adminPort`, `web.port` | `8080`, `9090`, `9090`, `3000` | Container and Service ports |
| `api.resources`, `worker.resources`, `web.resources` | see `values.yaml` | Requests and limits |
| `migration.enabled` | `true` | Renders the migration Job |
| `networkPolicy.enabled` | `true` | Renders the NetworkPolicies |
| `networkPolicy.egress.<destination>.to` | `[]` | Peers for PostgreSQL, Keycloak, Talaan, RMS, OTLP and webhooks. Empty means no rule. |
| `monitoring.serviceMonitor.enabled`, `monitoring.prometheusRule.enabled` | `true`, `true` | Render monitoring resources |
| `monitoring.labels` | `release: kube-prometheus-stack` | Labels that the Prometheus selectors match. Verify against the cluster. |
| `monitoring.alerts.*` | `300`, `5`, `0.05`, `0.5` | Alert thresholds (see [Monitoring and alerting](../operations/monitoring-and-alerting.md)) |
| `ingress.enabled` | `false` | Renders Emissary Mapping resources |
| `web.lan.enabled` | `false` | LAN access: LoadBalancer Service on 443, TLS sidecar, Certificate |
| `web.lan.loadBalancerIP` | `""` | Pinned with `metallb.io/loadBalancerIPs` |
| `web.lan.externalTrafficPolicy` | `""` (Kubernetes default `Cluster`) | `Local` keeps the client address for nginx limits, the NetworkPolicy and the API (SEC-44). Only nodes with a ready web pod answer, so the pod must run on a node the load balancer announces from (MetalLB skips nodes labelled `node.kubernetes.io/exclude-from-external-load-balancers`). With `Cluster`, `allowFrom` sees the forwarding node's address, which can be a CNI tunnel address |
| `web.lan.tls.issuerRef` | ClusterIssuer, name empty | Required when LAN access is on |
| `web.lan.tls.ipAddresses` | `[]` | Certificate IP SANs; include the LoadBalancer IP |
| `web.lan.allowFrom` | `[]` | Required when `web.lan.enabled` (SEC-16): the render fails with an empty list. NetworkPolicy peers for port 8443, e.g. `[{ipBlock: {cidr: 192.168.1.0/24}}]` |
| `web.lan.rateLimit.signinRate`, `signinBurst` | `20r/m`, `10` | nginx limit for `/signin`, `/api/auth/signin` and `/api/auth/callback`, per source address (SEC-15) |
| `web.lan.rateLimit.writeRate`, `writeBurst` | `120r/m`, `60` | nginx limit for every POST (server actions, form posts), per source address. With the default `Cluster` traffic policy the address is often the node's, so size these as a ceiling for everyone behind it |
| `api.rateLimit.perSecond`, `burst` | `10`, `60` | API token bucket per subject (per client address when unauthenticated), rendered as `PLM_RATE_LIMIT_PER_SECOND` and `PLM_RATE_LIMIT_BURST`. `perSecond: 0` turns it off |
| `ingress.host`, `ingress.webPrefix`, `ingress.apiPrefix` | empty, `/`, `/api/v1/` | Only used when ingress is enabled |

## Ingress

Ingress is disabled by default. When `ingress.enabled` is true the chart renders two Emissary `Mapping` resources (`getambassador.io/v3alpha1`) with the host from `ingress.host`. The chart never renders the Emissary `Host`; it must already exist.

Before enabling ingress, check the path handling. Both Mappings set `rewrite: ""`, so the request path reaches the Service unchanged. The API serves `/v1/...`, but the default `apiPrefix` is `/api/v1/`. Unless the gateway strips the prefix elsewhere, requests through `/api/v1/` will not match the API routes. Confirm the forwarding behaviour in a non-production environment first. see BACKLOG

## Rendering and validation

The CI `helm` job runs these checks, using the versions in [Testing](../development/testing.md):

```bash
helm lint deploy/helm/plm --strict --kube-version 1.36.0
for f in deploy/helm/plm/ci/*.yaml; do
  helm lint deploy/helm/plm --strict --kube-version 1.36.0 -f "$f"
done
helm template plm deploy/helm/plm --namespace plm --kube-version 1.36.0 -f deploy/helm/plm/ci/minimal-values.yaml
```

Then `kubeconform -strict -summary -ignore-missing-schemas -kubernetes-version 1.36.0` runs on each rendered file. Prometheus Operator and Emissary CRDs are not validated by kubeconform.

The `ci/` files render three shapes: minimal, high availability (two replicas, PodDisruptionBudgets rendered, a Talaan CA ConfigMap, an OTLP endpoint and external egress peers) and ingress. The sample values in `ci/` use placeholder hostnames and digests.

## Installing

Install through Argo CD or another GitOps controller ([GitOps](gitops.md)). For a laboratory cluster without GitOps, Helm can install directly:

```bash
helm upgrade --install plm oci://ghcr.io/<owner>/charts/plm \
  --version <chart-version> \
  --namespace <namespace> \
  -f <environment-values.yaml>
```

Replace `<owner>` with the registry owner used by the release workflow. The chart reference is documented in the release summary.

## Upgrading and rollback

See [Rollback](rollback.md). Migrations run before each install and upgrade, and are not reversed by a chart rollback.

## Chart README

The chart includes its own `deploy/helm/plm/README.md`. Its configuration table disagrees with `values.yaml` in two places, and this site follows `values.yaml` and the templates:

- The README gives the default of `talaan.mode` as `mock`. `values.yaml` and `values.schema.json` set `http`.
- The README lists `rms.mode`. The chart has no `rms` values block, and the application has no RMS integration.

The README also says the worker is scraped through a PodMonitor, which matches the templates. The chart README should be corrected by its owner.
