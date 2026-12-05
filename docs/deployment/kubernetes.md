# Kubernetes

PLM is deployed with the Helm chart in `deploy/helm/plm`. This page describes what the chart creates in a namespace, what the cluster must already provide, and how to check a rollout. Values and rendering are in [Helm chart](helm.md). Deployment through GitOps is in [GitOps](gitops.md).

## What the chart creates

| Kind | Name pattern | Component | Notes |
|---|---|---|---|
| Deployment | `<fullname>-api` | API (`plm serve`) | Rolling update with `maxSurge: 1`, `maxUnavailable: 0` |
| Deployment | `<fullname>-worker` | Worker (`plm worker`) | No Service. Metrics are scraped through a PodMonitor. |
| Deployment | `<fullname>-web` | Web frontend | Rendered when `web.enabled` is true. Its image is built from `apps/web`. |
| Job | `<fullname>-migrate` | `plm migrate` | Helm `pre-install,pre-upgrade` hook and Argo CD `PreSync` hook |
| Service | `<fullname>-api`, `<fullname>-web` | HTTP access inside the cluster | The worker has no Service |
| ServiceAccount | `<fullname>` | Pod identity | No RBAC rules; token automount disabled |
| ConfigMap | `<fullname>-api`, `<fullname>-web` | Non-secret configuration | The Deployments carry a checksum annotation, so a change restarts the pods |
| NetworkPolicy | per component | Default-deny ingress and egress | See below |
| PodDisruptionBudget | per component | Availability during drains | Rendered for a component when its replica count is greater than one (`minAvailable: 1`) |
| ServiceMonitor | `<fullname>-api` | Prometheus scrape of the API admin port | Requires the Prometheus Operator CRDs |
| PodMonitor | `<fullname>-worker` | Prometheus scrape of the worker admin port | Requires the Prometheus Operator CRDs |
| PrometheusRule | `<fullname>` | Alert rules | See [Monitoring and alerting](../operations/monitoring-and-alerting.md) |
| Mapping (Emissary) | `<fullname>-api`, `<fullname>-web` | Gateway routes | Only when `ingress.enabled` is true |
| Service (LoadBalancer), Certificate, ConfigMap | `<fullname>-web-lan`, `<fullname>-web-lan-tls`, `<fullname>-web-lan-proxy` | LAN access to the web UI over TLS | Only when `web.lan.enabled` is true |

The chart creates no Secret. It references existing Secrets by name.

## Ports and probes

| Component | Container ports | Startup probe | Liveness probe | Readiness probe |
|---|---|---|---|---|
| API | `http` 8080, `admin` 9090 | `GET /livez` on admin, every 2 s, 30 failures allowed | `GET /livez` on admin, every 10 s, 3 s timeout | `GET /readyz` on admin, every 5 s, 3 s timeout |
| Worker | `admin` 9090 | `GET /livez`, as above | `GET /livez`, as above | `GET /readyz`, as above |

`/readyz` pings PostgreSQL. A failing database therefore removes API pods from the Service without restarting them.

The web Deployment probes `GET /api/health` on its `http` port. The route is `apps/web/app/api/health/route.ts`. It returns `{"status": "ok"}` without authentication or dependency checks. The probe itself has not been run in these pages' verification.

## Security context

Pods and containers follow the restricted pod security profile:

- Pod: `runAsNonRoot`, UID and GID 65532, `seccompProfile: RuntimeDefault`.
- Container: `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `privileged: false`, all capabilities dropped.
- Writable paths are `emptyDir` volumes only: `/tmp` (64 MiB for API and worker, 16 MiB for the migration Job).
- `automountServiceAccountToken: false` on the pod and the ServiceAccount.
- `enableServiceLinks: false`.

The migration Job does not reference the release ServiceAccount, because that resource does not exist yet during `pre-install`.

## Network policies

Each component has its own policy. With the default values:

| Component | Ingress allowed | Egress allowed |
|---|---|---|
| API | web pods and extra peers from `networkPolicy.ingress.api` on 8080; monitoring namespace on 9090 | DNS; PostgreSQL, Keycloak, Talaan, RMS and OTLP destinations once their `to` peers are set |
| Worker | monitoring namespace on 9090 | DNS; PostgreSQL, Talaan, RMS, OTLP and webhook destinations once their `to` peers are set |
| Web | extra peers from `networkPolicy.ingress.web` on 3000; with `web.lan.enabled`, `web.lan.allowFrom` on 8443 (required: the render fails when it is empty) | DNS; Keycloak; the API on 8080 |
| Migration Job (`<fullname>-migrate`, a Helm and Argo CD hook) | none | DNS and PostgreSQL only (`networkPolicy.egress.postgres`), SEC-16 |

An egress destination with an empty `to` list renders no rule, so the default blocks it. The defaults in `values.yaml` leave every external destination empty. Set them in the environment values file, and check the rendered policies. The chart's comments note that probe traffic is handled differently by each CNI; verify the probes after the policies are applied.

## Cluster prerequisites

The release namespace must already contain:

| Item | Used by | Notes |
|---|---|---|
| Image pull secret (default name `ghcr-pull`) | all pods | Created outside this repository |
| Secret `plm-api-secrets` (default) | API, worker, migration | Keys `database-url`, `outbox-signing-secret`, `talaan-password`. See [Configuration and secrets](configuration-and-secrets.md). |
| Secret `plm-web-secrets` (default) | web | Keys `auth-secret`, `keycloak-secret` |
| ConfigMap with `ca.crt` (optional) | API, worker | Referenced by `talaan.caConfigMap` |
| ConfigMap with `ca.crt` (optional) | API, web | Referenced by `oidc.caConfigMap` (an issuer behind an internal CA) |
| PostgreSQL 17 reachable from the namespace | API, worker, migration | The database must allow the `btree_gist` extension to be created |
| OIDC issuer reachable from the API | API | Discovery runs at startup |
| Talaan endpoint reachable from the API and worker | API, worker | Required in `http` mode |
| Prometheus Operator CRDs | ServiceMonitor, PodMonitor, PrometheusRule | Only when `monitoring.*` is enabled |
| Emissary-ingress CRDs and an existing Host | Mapping | Only when `ingress.enabled` is true |
| cert-manager with an Issuer or ClusterIssuer, and a LoadBalancer implementation (e.g. MetalLB) | LAN access | Only when `web.lan.enabled` is true |
| Argo CD (or another GitOps controller) | sync hooks | The chart works with Helm alone, but the migration hook is Argo-aware |

The chart does not install PostgreSQL, Keycloak, Talaan, RMS, an ingress controller, Prometheus or any Secret.

## Rollout check

After a sync, check in order:

1. The migration Job completed:

    ```bash
    kubectl -n <namespace> logs job/<release>-migrate
    ```

    Expected: `migration applied` lines on the first run with new files, or no migration lines on a rerun.

2. The pods are ready:

    ```bash
    kubectl -n <namespace> get pods -l app.kubernetes.io/instance=<release>
    ```

3. The API admin endpoint is ready (from the release's `NOTES.txt`):

    ```bash
    kubectl -n <namespace> port-forward svc/<release>-api 9090:9090
    curl -s localhost:9090/readyz
    ```

    Expected: `ready`.

4. Authenticated smoke check: `GET /v1/integrations/health` with a valid token should return `200` with `postgres` and `talaan` both `ok`.

5. Worker is running: its logs include `worker started`, and the metric `plm_outbox_pending` is present on the worker admin port.

The chart's `NOTES.txt` prints these checks at install time.

## Not implemented yet

!!! warning "Not implemented yet"
    Environment-specific values files (`values-dev.yaml`, `values-staging.yaml`, `values-production.yaml`), horizontal autoscaling, and a deployment smoke test job are not in the repository. see BACKLOG
