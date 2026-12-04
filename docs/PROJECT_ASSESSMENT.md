# Project Assessment

Assessment carried out on 2026-12-04, before implementation, against
[the specification](PLM_Project_Requirements_and_Architecture.md). Findings are labelled **Observed**
(checked directly) or **Assumed** (not verifiable at assessment time).

## 1. Starting point

| Item | Finding | Evidence |
|---|---|---|
| Existing PLM code | None. No local checkout, and no repository named `*plm*` under the owner's account or its organizations | Observed: local search and `gh repo list` for the account and each org |
| Repository | Created `aice09/plm-platform`, private | Observed |
| Spec conflicts with existing code | None (greenfield) | — |

## 2. Target environment

| Area | Finding | Consequence |
|---|---|---|
| Kubernetes | 1.36, 6 nodes (3 control plane, 3 workers) | Chart targets `kubeVersion >= 1.30` |
| Capacity | Worker CPU **requests** 77–98 % allocated, two nodes at 91–100 % memory | Requests kept tiny (API 25m/96Mi, worker 10m/64Mi, web 25m/128Mi). No Temporal, Redis or broker |
| Admission | Kyverno PSS-style policies (no capabilities, host namespaces/paths/ports, NodePort, `latest` tags) | Chart runs non-root, read-only root FS, all capabilities dropped, seccomp RuntimeDefault; schema rejects `latest` |
| GitOps | Argo CD from the owner's infrastructure repository; apps sync manually; several unrelated apps OutOfSync | New `plm-n1*` apps synced selectively, never the root app |
| Ingress | Emissary with a wildcard `Host`; adding another `Host` under the wildcard broke all sites once | Chart renders only a `Mapping`, disabled by default |
| Database | CloudNativePG operator; one cluster per app | PLM gets its own 1-instance cluster; the chart never installs Postgres |
| Registry | GHCR via Actions, with a `ghcr-pull` pull secret pattern | Images `ghcr.io/aice09/plm-api` and `ghcr.io/aice09/plm-web` |
| Monitoring | kube-prometheus-stack, Grafana, Loki, Tempo, Alloy | ServiceMonitor/PodMonitor/PrometheusRule in the chart; OTLP traces optional |
| Keycloak | Cluster Keycloak with realms per app; it **does not federate Talaan** | Identity mapping table ([ADR-0004](DECISIONS.md#adr-0004-keycloak-subject-mapped-to-a-stable-talaan-identity)) |
| Talaan | Running in-cluster (LDAP and HTTP API). The change feed is restricted to admin/directory managers | Read-only search plus polling reconciliation ([ADR-0005](DECISIONS.md#adr-0005-talaan-directory-contract-and-reconciliation-by-polling)) |
| RMS, Data Sharing, Data Storage API, MLP | **Not present** | Ports and contract-faithful test doubles only ([ADR-0010](DECISIONS.md#adr-0010-integrations-without-a-real-backend-are-ports-plus-test-doubles)) |
| Temporal | Not present | PostgreSQL state machines ([ADR-0002](DECISIONS.md#adr-0002-postgresql-backed-workflows-instead-of-temporal-for-now)) |
| Staging environment | None | Owner chose a non-production namespace on the existing cluster ([ADR-0011](DECISIONS.md#adr-0011-first-deployment-target)) |
| Docs hosting | GitHub plan does not publish Pages from private repositories. Backstage runs in the cluster (TechDocs not verified) | MkDocs built and validated in CI. Hosting is an open decision (BACKLOG DOC-2) |

## 3. Open decisions from spec §28

| Decision | Evidence | Recommendation | Record |
|---|---|---|---|
| Repository layout and stack | Greenfield | Go modular monolith plus Next.js, as in spec §19 | ADR-0001 |
| Workflow engine | No Temporal; tight capacity | PostgreSQL state machines behind a port | ADR-0002 |
| Keycloak realm and claims | No federation; owner approved realm `plm` | Map `(iss, sub)` to Talaan; optional trusted claim | ADR-0004, ADR-0011 |
| Talaan API, stable ID, events | HTTP search with `entryUUID`; feed admin-only | Read-only account, polling reconciliation | ADR-0005 |
| RMS / Data Sharing contracts | Systems absent | Define ports when each phase starts; mocks for tests | ADR-0010 |
| Project code format | None existing | `PREFIX-YYYY-NNNN`, PLM is the authority | ADR-0008 |
| Classification taxonomy | None existing | `PUBLIC`, `INTERNAL`, `CONFIDENTIAL`, `RESTRICTED` (default proposal; **owner to confirm**) | BACKLOG GOV-4 |
| Approval policy configurability | — | One step per kind first; matrix later | ADR-0007, BACKLOG GOV-2 |
| Finance source and currencies | No finance system found | Budgets in minor units plus ISO 4217; actuals by import later | BACKLOG FIN-* |
| Retention, legal hold, audit retention | Not specified by the owner | Never delete; retention rules are an **owner decision** | BACKLOG AUD-3 |
| Multi-region, DR | Single cluster | Single region; backups to object storage after approval | BACKLOG OPS-2 |
| Scale and SLOs | Not specified | Propose 99.5 % monthly availability and p95 < 300 ms for reads (OPERATIONS.md) | BACKLOG OPS-4 |

## 4. Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Cluster CPU requests nearly exhausted | Pods unschedulable | Minimal requests; one replica per component in non-production |
| Username-based identity mapping | Account takeover if usernames are self-editable | Realm forbids registration and username edits (ADR-0004); prefer the trusted claim |
| No external anchor for the hash chain | A DBA could rewrite history undetected | BACKLOG AUD-2 |
| No CNPG backups until object storage is approved | Data loss on volume failure | `pg_dump` before risky releases; BACKLOG OPS-2 needs owner approval |
| Large scope versus delivery time | Partial delivery | Vertical slices in spec §23 order; status reported per slice |
