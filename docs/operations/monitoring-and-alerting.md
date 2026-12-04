# Monitoring and alerting

This page lists the metrics, alerts, service-level objectives (SLOs), dashboard, endpoints and log fields that the code and chart provide.

## Endpoints

Both `serve` and `worker` run an admin server on `PLM_ADMIN_ADDR` (default `:9090`). The chart exposes it only to the monitoring namespace, through the NetworkPolicy.

| Path | Component | Response |
|---|---|---|
| `GET /livez` | API, worker | `ok` while the process runs |
| `GET /readyz` | API, worker | `ready` when PostgreSQL answers a ping within 2 seconds; otherwise `503` with `not ready` |
| `GET /metrics` | API, worker | Prometheus text format |

The public API does not expose metrics. `GET /v1/integrations/health` (authenticated) reports the status of `postgres` and `talaan`. It is for operators, not for Prometheus.

## Scrape configuration

| Resource | Target | Interval (default) |
|---|---|---|
| ServiceMonitor `<fullname>-api` | API Service, port `admin`, path `/metrics` | `monitoring.serviceMonitor.interval`, 30 s |
| PodMonitor `<fullname>-worker` | Worker pods, port `admin`, path `/metrics` | same |

The `jobLabel` is `app.kubernetes.io/component`, so the job label is `api` or `worker`. The alert rules depend on those job values.

## Metrics

| Metric | Type | Labels | Emitted by | Meaning |
|---|---|---|---|---|
| `plm_http_requests_total` | counter | `route`, `method`, `code` | API | Requests by route pattern, method and status code. Unmatched paths use `route="unmatched"`. |
| `plm_http_request_duration_seconds` | histogram | `route`, `method` | API | Request latency. Buckets: 5 ms, 10 ms, 25 ms, 50 ms, 100 ms, 250 ms, 500 ms, 1 s, 2.5 s, 5 s. |
| `plm_outbox_pending` | gauge | none | Worker | Undelivered outbox rows |
| `plm_outbox_oldest_pending_seconds` | gauge | none | Worker | Age of the oldest undelivered outbox row |
| `plm_outbox_delivered_total` | counter | none | Worker | Outbox rows marked delivered |
| `plm_outbox_delivery_failures_total` | counter | none | Worker | Failed webhook attempts (one per failed URL call) |
| `plm_reconciliation_drift_total` | counter | none | Worker | New drift findings recorded by reconciliation. Already-open findings are not counted again. |
| `plm_rms_drift_total` | counter | none | Worker | New RMS reconciliation findings. Only when `PLM_RMS_MODE` is set to an adapter. |
| `plm_rms_requests_running_stale` | gauge | none | Worker | RMS requests RUNNING for more than 24 hours. Refreshed every 15 seconds. Only when `PLM_RMS_MODE` is set to an adapter. |

The Prometheus client library also exposes the standard Go runtime and process metrics on the same endpoint.

The gauges `plm_outbox_pending` and `plm_outbox_oldest_pending_seconds` are refreshed every 15 seconds. `plm_outbox_delivered_total` and the failure counter change with each delivery attempt.

## Alerts

The PrometheusRule (`deploy/helm/plm/templates/prometheusrule.yaml`) defines these alerts. Thresholds come from `monitoring.alerts` in `values.yaml`, and every expression is limited to the release namespace.

| Alert | Severity | Condition | For | Default threshold |
|---|---|---|---|---|
| `PLMAPIDown` | critical | No healthy API target is scraped, or the `up` series is absent | 5 minutes | `up == 0` or absent |
| `PLMAPIErrorRatioHigh` | warning | Share of 5xx responses over 5 minutes | 10 minutes | `monitoring.alerts.apiErrorRatio` = 0.05 |
| `PLMAPILatencyP95High` | warning | p95 latency over 5 minutes | 10 minutes | `monitoring.alerts.apiP95LatencySeconds` = 0.5 |
| `PLMWorkerDown` | critical | No healthy worker target is scraped, or the `up` series is absent | 5 minutes | `up == 0` or absent |
| `PLMOutboxLagHigh` | warning | Oldest undelivered outbox row is older than the threshold | 10 minutes | `monitoring.alerts.outboxOldestPendingSeconds` = 300 |
| `PLMOutboxDeliveryFailures` | warning | More than the threshold of failed deliveries in 15 minutes | 5 minutes | `monitoring.alerts.outboxFailuresPer15m` = 5 |
| `PLMReconciliationDrift` | warning | Drift counter increased in the last hour | 5 minutes | any increase |

The `PLMAPI*` and `PLMWorker*` down alerts are rendered only when that component is enabled. Otherwise `absent()` would fire permanently.

**Not in the chart yet: RMS stuck operations.** Polling an RMS operation never gives up on its own, so an operation RMS never finishes stays `RUNNING` silently. The gauge `plm_rms_requests_running_stale` counts RUNNING requests accepted more than 24 hours ago. It is exported only when `PLM_RMS_MODE` is set to an adapter. No Helm change is made here; to alert, add a rule like this to the monitoring values or a local PrometheusRule:

```yaml
- alert: PLMRMSOperationStuck
  expr: max(plm_rms_requests_running_stale) > 0
  for: 1h
  labels:
    severity: warning
  annotations:
    summary: RMS operations have been RUNNING for more than 24 hours
    description: Check the RUNNING resource requests in rms_resource_requests and the RMS operation status before retrying anything.
```

The equivalent PromQL is `max(plm_rms_requests_running_stale) > 0` held for one hour. The alert is a signal to look, not proof of failure: RMS may simply be slow.

## Service-level objectives

Proposed defaults, set in `monitoring.slo` (the owner has not confirmed them yet; see [Project assessment](../PROJECT_ASSESSMENT.md)). They are rendered only when the API is enabled.

| SLO | Indicator | Default target | Window |
|---|---|---|---|
| Availability | Share of API requests that are not 5xx | `availabilityTarget` = 0.995 | 30 days |
| Read latency | Share of `GET` requests faster than `latencyThresholdSeconds` (0.25 s) | `latencyTarget` = 0.95 | 30 days |

`latencyThresholdSeconds` is a string and must be one of the histogram buckets; the schema enforces this.

Recording rules (group `plm.slo`), each for the windows `5m`, `30m`, `1h` and `6h`:

- `plm:api_errors:ratio_rate<window>`: 5xx share. It is 0, not empty, when there were no 5xx responses.
- `plm:api_read_slow:ratio_rate<window>`: share of `GET` requests slower than the threshold.

With no traffic in a window the ratio is `NaN`, and no alert fires.

Multi-window burn-rate alerts, where the budget is `1 - target`:

| Alert | Severity | Condition | For |
|---|---|---|---|
| `PLMAPIAvailabilityBudgetBurnFast` | critical | 1h and 5m error ratio above 14.4 × budget (budget gone in about 2 days) | 2 minutes |
| `PLMAPIAvailabilityBudgetBurnSlow` | warning | 6h and 30m error ratio above 6 × budget (budget gone in about 5 days) | 15 minutes |
| `PLMAPILatencyBudgetBurnFast` | critical | 1h and 5m slow-read ratio above 14.4 × budget | 2 minutes |
| `PLMAPILatencyBudgetBurnSlow` | warning | 6h and 30m slow-read ratio above 6 × budget | 15 minutes |

## Dashboard

The chart ships a Grafana dashboard "PLM" (uid `plm-overview`) as a ConfigMap labelled for the Grafana sidecar (`monitoring.dashboard.labels`, default `grafana_dashboard: "1"`), in the folder set by `monitoring.dashboard.folder`.

Panels:

- 30-day availability and fast-read SLIs, with the error budget left for each.
- Error and slow-read ratios.
- Requests by route, latency p50/p95/p99, responses by status.
- `up` for api and worker.
- Outbox backlog and delivery.
- Reconciliation drift.

Choose the namespace with the dashboard's `namespace` variable.

The sidecar only reads the namespaces it is configured for. If the release namespace is not one of them, set `monitoring.dashboard.namespace` to one that is; the ConfigMap is then created there.

!!! note "Alert wording"
    The `PLMReconciliationDrift` description refers to a downstream system. The drift the metric counts is between PLM's references and the Talaan directory (see [Directory drift](runbooks/directory-drift.md)).

Runbooks: [Outbox backlog](runbooks/outbox-backlog.md) for the outbox alerts, [Directory drift](runbooks/directory-drift.md) for reconciliation, [Approval stuck](runbooks/approval-stuck.md) for governance backlog, and [Migration failure](runbooks/migration-failure.md).

## Logs

Logs are JSON lines on standard output. Every line from the process includes `cmd`, `version` and `commit`.

Request lines (`msg` = `http`) carry `method`, `route`, `status`, `duration_ms` and `correlation_id`. Failed requests with an unclassified error log `request failed` with `err` and `path`. A panic logs `panic`.

Worker lines include `worker task failed` with `task` (`outbox`, `outbox-metrics`, `membership-expiry`, `directory-reconciliation`, `rms-dispatch`, `rms-measure` or `rms-reconciliation`) and `err`. Reconciliation logs `directory drift` at warning level with `unknown_references` and `projects_affected`. Outbox delivery failures log `outbox delivery failed` with `event_id`, `attempt` and `err`.

Set `PLM_LOG_LEVEL` to `debug` for more detail. Logs must not contain tokens or secrets; keep it that way when adding log lines.

## Tracing

Tracing is enabled when `OTEL_EXPORTER_OTLP_ENDPOINT` is set. The API wraps its HTTP handler with OpenTelemetry instrumentation, and the W3C trace-context and baggage propagators are installed. The worker does not create spans for its jobs.

## Not implemented yet

!!! warning "Not implemented yet"
    Alerts for failed workflows, approval backlog age, integration failures and Talaan availability, and audit-log export are not implemented. Specification section 19.6 and 34.3 list these. see BACKLOG
