# Troubleshooting

Start with the symptom. Each row names the likely cause, the check that confirms it and the next step. Error responses have the form `{"error": {"code", "message", "correlation_id"}}`. Use the `correlation_id` to find the matching log lines (field `correlation_id`).

## Startup

| Symptom | Likely cause | Check | Action |
|---|---|---|---|
| Process exits with code `2` and logs `invalid configuration` | A required variable is missing or inconsistent (see the validation rules in [Configuration](../getting-started/configuration.md)) | Read the `err` field in the log | Set the variable, or correct the mode |
| Error that `PLM_TALAAN_MODE=mock needs PLM_ALLOW_MOCKS=true` | Mock mode without the guard | Environment | Use `http` in deployed environments. In local development, set `PLM_ALLOW_MOCKS=true`. |
| Error that `PLM_TALAAN_URL, PLM_TALAAN_BASE_DN and PLM_TALAAN_USERNAME are required` | Talaan `http` mode without its settings | Environment | Set the three variables |
| Resource request endpoints answer `503` with `dependency_unavailable` and "resource management (RMS) is not configured" | `PLM_RMS_MODE` is `disabled`, the default, and no RMS adapter exists yet | `PLM_RMS_MODE` in the environment | Expected in deployed environments. The resource endpoints stay closed until an adapter is delivered (see [Resource management](../architecture/rms.md)). |
| Error that `PLM_OUTBOX_SIGNING_SECRET must be at least 32 bytes` | Webhook URLs are set and the signing secret is too short | Secret value length only; never print the value | Replace the secret with a longer one |
| Process exits with code `1` during startup, mentioning the OIDC issuer | Issuer unreachable, wrong `PLM_OIDC_ISSUER`, or TLS failure | `curl` the issuer's discovery document from the pod's network | Fix the issuer URL or the network policy egress |
| `migrate` fails with a database error about the `btree_gist` extension | The database role cannot create the extension | Migration Job logs | Ask the database owner to install the extension (`CREATE EXTENSION btree_gist`), then rerun the migration Job |
| `migrate` waits for a long time | Another session holds the migration advisory lock | `pg_locks` and `pg_stat_activity` on the database (read-only) | See [Migration failure](runbooks/migration-failure.md) |
| `GET /readyz` returns `503` with `not ready` | PostgreSQL ping failed within 2 seconds | `PLM_DATABASE_URL`, network policy egress, database health | Restore database reachability. Do not restart pods to fix it. |

## Authentication

| Symptom | Cause | Check | Action |
|---|---|---|---|
| `401` `unauthenticated` with `a bearer token is required` | No `Authorization` header, or the header does not start with `Bearer ` | Client code | Send `Authorization: Bearer <token>` |
| `401` with `invalid token` on every call | Signature, issuer, audience or expiry check fails | Decode the token claims (not the signature) in a safe tool; compare `iss` with `PLM_OIDC_ISSUER` and `aud` with `PLM_OIDC_AUDIENCE` | Get a token from the right realm and client, with the expected audience |
| Access refused for a valid token | The token's username does not match a Talaan directory account, or the token has no username claim | Compare `preferred_username` with the directory `uid`. Check `PLM_OIDC_TALAAN_CLAIM` if it is set. | Create or correct the directory account, or fix the token mapper. Ask the owner of the directory data. |
| `403` `forbidden` with `inactive subject` on the project list | The directory marks the user inactive | Directory account state | Confirm with the directory owner |
| `403` on project creation | The subject is not an internal user, or is inactive | `GET /v1/me` shows `relationship` and `active` | Use an internal account |

## Projects and access

| Symptom | Cause | Action |
|---|---|---|
| `404` `not_found` with `project not found` for a project the user expects to see | The user has no project role on it. Department membership, having created the project, or being an initiator grants no access. | Add the user as a member with a role, or check that the responsibility holder is set correctly. See [Project initiation](../workflows/project-initiation.md). |
| `404` on a project after a responsibility change | The previous holder lost the implied role; this is intended | Check `GET /v1/projects/{ref}/history` for the change |
| `403` `forbidden` for an action | The role does not carry the permission | Compare the role with the permission list in [Security](../architecture/security.md) (project roles section) |
| `403` for an external collaborator reading a project | The project is `RESTRICTED`, or the role is not `external_collaborator` | Check the project classification and the membership |
| Project list and detail disagree for an external user | Not expected: the list and the detail apply the same read permission rule | Check the project's `classification` and the member's role, then report the case with the `correlation_id` values. See [Security](../architecture/security.md), attribute rules. |
| `409` `invalid_transition` | The action is not allowed from the current state | Check [Lifecycle](../product/lifecycle.md) for the allowed actions |
| `409` `approval_required` | The action is governed and needs an approval | Open a change request and decide it (see [Approvals](../workflows/approvals.md)) |
| `409` `conflict` when requesting a change | A matching approval is already pending | See [Approval stuck](runbooks/approval-stuck.md) |
| `412` `version_mismatch` | The project changed since the client read it | Reload the project, read the new `ETag`, and retry with `If-Match` |
| `428` `precondition_required` | A `PATCH`, lifecycle action or responsibility change was sent without `If-Match` | Read the project and send its `ETag` as `If-Match` |
| `403` `forbidden` "linked to another directory account" or "already linked to another login" | The Keycloak login and the directory account disagree (for example, an account was recreated) | An administrator removes the stale `identity_links` row for that directory account. See [Second-link refusal](runbooks/second-link-refusal.md) to confirm the cause and [Identity link removal](runbooks/identity-link-removal.md) for the procedure. |
| `401` `invalid token` for a token from the web client | The token's `azp` is not in `PLM_OIDC_AUTHORIZED_PARTIES` | Set the web client id in `PLM_OIDC_AUTHORIZED_PARTIES` (Helm: `oidc.authorizedParties`) |
| `423` `governance_frozen` | A governance freeze is active | Read `freeze_reason` in the project response. Follow [Approvals](../workflows/approvals.md) to resolve the freeze. |
| `422` `validation_failed` with `Idempotency-Key was already used for a different request` | The key is bound to the first request's body | Use a new key for a new request |
| `409` `conflict` with `retry the request` on a repeated POST | An earlier attempt with the same key failed before it stored a response | Retry after a short wait |
| `409` `conflict` with `the original request is still in progress` | An earlier request with the same key has not finished | Wait, then retry |
| `422` `validation_failed` | Invalid JSON, or a field the API does not accept (unknown fields are refused) | Remove the field and retry |

## Dependencies and data

| Symptom | Cause | Action |
|---|---|---|
| `503` `dependency_unavailable` on project creation or directory calls | Talaan is unreachable or its response cannot be read | `GET /v1/integrations/health` shows the `talaan` status. Check network egress and the Talaan service. |
| `GET /v1/integrations/health` returns `503` | The PostgreSQL or Talaan check failed | Read the body. Each dependency reports `ok` or an error. |
| `500` `internal` with `internal error; quote the correlation id when reporting it` | Unclassified server error; details are hidden on purpose | Search logs by `correlation_id` (`request failed` lines carry `err` and `path`) |
| `PLMReconciliationDrift` fires | A department reference is missing or has moved in the directory | See [Directory drift](runbooks/directory-drift.md) |
| Webhook subscriber receives duplicates | At-least-once delivery, and retries re-send to earlier URLs | Deduplicate on the event `id` (see [Integrations](../architecture/integrations.md)) |

## Ingress and frontend

| Symptom | Cause | Action |
|---|---|---|
| `404` for `/api/v1/...` through the gateway | The gateway forwards the path unchanged, while the API serves `/v1/...` | Confirm the path handling before enabling ingress (see the ingress section of [Helm chart](../deployment/helm.md)) |
| Web pods are not ready | The liveness route `/api/health` does not respond. It returns `{"status": "ok"}` with no dependency checks, so a failure points at the container or its configuration. | Check the web pod logs and the web image |

## Escalation

When a symptom is not listed, collect: the release (commit, image digests, chart version), the time window, the `correlation_id` values of failing requests, and the matching log lines. Do not include tokens, passwords or database URLs in tickets.
