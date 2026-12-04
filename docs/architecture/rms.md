# Resource management (RMS)

Projects request resources through PLM. The Resource Management System (RMS) validates quota and
capacity, provisions, and owns the allocation and its lifecycle. PLM records each request, submits it,
tracks the RMS operation until it finishes, and keeps a read-only projection of what RMS reports
(specification sections 10 and 18.3, phase 6). Decision record: [ADR-0016](../DECISIONS.md#adr-0016-resource-requests-through-a-port-a-dispatched-request-queue-and-a-projection).

!!! warning "Partly implemented"
    The port, the request lifecycle, the projection and reconciliation exist, with an in-memory mock.
    No real RMS adapter exists, because RMS is not in the target environment. Governance approval of
    resource requests, the owner, cost center and date fields of section 10, and a finance link are not
    implemented. See [Integrations](integrations.md#resource-management-system-rms) for the port contract.

## Flow

```text
POST resource-requests (202, PENDING)
  -> authz: resources.request; project must be ACTIVE and not frozen
  -> RMS Check: quota and capacity (refused: 422, nothing recorded)
  -> record request + journal event + outbox row (one transaction)
worker dispatch
  -> Submit to RMS, idempotency key = request id          PENDING -> RUNNING
  -> poll Operation until RMS reports the end              RUNNING -> SUCCEEDED | FAILED
  -> SUCCEEDED: projection rows created from RMS resources
worker reconciliation (every 15 min)
  -> compare projections with RMS; record drift; RMS values win
```

## Request status

| Status | Meaning |
|---|---|
| `PENDING` | Recorded by PLM; RMS has not accepted it yet. Transient errors keep it here with backoff. |
| `RUNNING` | RMS accepted it and returned an operation id. PLM polls the operation. |
| `SUCCEEDED` | RMS confirmed the allocation. The projection now lists its resources. |
| `FAILED` | RMS reported the operation failed, RMS refused the request outright, or ten submissions failed. `failure_reason` says which. |

A request never becomes `SUCCEEDED` before RMS says so, and a transient error never makes it `FAILED`.
`FAILED` and `SUCCEEDED` are final.

## Idempotency and retries

- The request id is the idempotency key. Every submission sends it, so a retry after a lost response
  returns the operation RMS already created.
- The `Idempotency-Key` header replays a repeated `POST` with the stored response. Reusing the key with a
  different body is refused (`422`).
- Retries wait 2, 4, 8 seconds and so on, capped at one hour.

## Projection and reconciliation

The projection (`rms_resources`) only holds resources that RMS reports. Reconciliation compares it with
RMS for each project that has succeeded requests or projections, and records each divergence in
`rms_drift`:

| Kind | Meaning | PLM action |
|---|---|---|
| `missing_in_rms` | The projection lists a resource RMS no longer reports | Recorded for review; the projection is kept |
| `unknown_to_plm` | RMS reports a resource PLM has no projection for | Recorded for review; no projection is created |
| `state_mismatch` | Status, quantity, region or type differ | Recorded; the projection takes the RMS values |

Each new finding writes one `resource_drift_detected` journal event. A finding is resolved on a later pass
when the divergence has gone. Each project is checked in its own transaction. If RMS fails for one project,
that project is skipped and keeps its open findings; the others are still checked.

A resource that RMS reports under a different project is never moved. It is recorded as a
`project_conflict` finding and the owner keeps its projection. Reconciliation never resolves a
`project_conflict` finding, so it stays open.

A platform administrator (`plm-admin`) closes it with `POST /v1/projects/{ref}/resource-conflicts/{rms_resource_id}/resolve`
and a required `reason` (RMS-3). The reason is written to the journal as `resource_drift_resolved`. The project
owner cannot resolve it: a projection belongs to a project, not to a person, so the model has no resource owner.
Both the feature gate (503 without RMS) and the admin check apply.

Requests that stay `RUNNING` are polled until RMS finishes them. The gauge `plm_rms_requests_running_stale`
counts those accepted more than 24 hours ago; see [Monitoring](../operations/monitoring-and-alerting.md).

## API

| Method and path | Permission | Notes |
|---|---|---|
| `POST /v1/projects/{ref}/resource-requests` | `resources.request` | Body: `resource_type`, `quantity`, optional `region`, `purpose`. Returns `202`. |
| `GET /v1/projects/{ref}/resource-requests` | `resources.read` | Oldest first. |
| `GET /v1/projects/{ref}/resource-requests/{id}` | `resources.read` | A request of another project is `404`. |
| `GET /v1/projects/{ref}/resources` | `resources.read` | The projection. |

Every endpoint answers `503 dependency_unavailable` while `PLM_RMS_MODE` is `disabled`, which is the
default. Permissions are the existing role permissions: owner, manager and technical lead may request.
Sponsors and viewers may read. Anyone without a project role gets `404`.

## Configuration

| Variable | Values | Notes |
|---|---|---|
| `PLM_RMS_MODE` | `disabled` (default), `mock` | `mock` needs `PLM_ALLOW_MOCKS=true`. Never set it in a deployed environment. |

The worker runs the dispatch and reconciliation tasks only when an adapter is configured.

## Limits

- Only `ACTIVE`, not governance-frozen projects may request resources.
- No approval step yet for resource requests (ADR-0016, A3).
- The mock is in-memory. The API and the worker in separate processes do not share its state.
- Owner, cost center, classification and date fields are not sent or stored (ADR-0016, A5).
