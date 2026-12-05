# Configuration

PLM reads all configuration from environment variables in `services/api/internal/platform/config/config.go`. Secrets are injected as environment variables from Kubernetes Secrets. The repository commits no secret values. An environment value that is set but empty counts as unset.

## Environment variables

| Variable | Default | Used by | Purpose |
|---|---|---|---|
| `PLM_DATABASE_URL` | none | all commands (required) | PostgreSQL connection string in `pgx` URL format. Required by `migrate`, `serve` and `worker`. |
| `PLM_HTTP_ADDR` | `:8080` | `serve` | Public API listen address. |
| `PLM_ADMIN_ADDR` | `:9090` | `serve`, `worker` | Admin listen address: `/livez`, `/readyz`, `/metrics`. |
| `PLM_LOG_LEVEL` | `info` | all | Log level for the JSON logger. Standard `slog` level names are accepted. |
| `PLM_RATE_LIMIT_PER_SECOND` | `10` | `serve` | Token refill rate per subject (SEC-15). A request over the limit gets `429 rate_limited` with `Retry-After`. Unauthenticated requests are limited per client address with the same settings. `0` turns the limit off; a negative or non-numeric value stops startup. |
| `PLM_RATE_LIMIT_BURST` | `60` | `serve` | Bucket size: how many requests a subject can make at once before the refill rate applies. Must be a whole number, 1 or more. |
| `PLM_DIRECTORY_SYNC_INTERVAL` | `10m` | `worker` | How often the worker copies the directory source into PLM's tables (ADR-0021). A duration above 0 and at most `15m`; a longer value stops startup. A requested sync (`POST /v1/admin/directory/sync`) runs within about 15 seconds regardless. |
| `PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT` | `50` | `worker` | The most of the active users one sync run may deactivate or strip of their organization (their department is missing), in percent (1 to 100). Up to 5 users may always be removed. Removing every active user is refused whatever the floor, unless the limit is 100. A larger removal (a partial read of the source, for example) fails with `too_many_removals` and changes nothing; to let an intended removal through, raise the value, roll out the worker, wait for a successful sync, then revert it. |
| `PLM_SHARING_MISSING_THRESHOLD` | `0.2` | `worker` | Share of directory reads (grantees and sponsors) that may come back missing in one revalidation run before revocations stop and an alert is logged (SHR-9). Must be above 0 and at most 1. |
| `PLM_OIDC_ISSUER` | none | `serve` (required) | OIDC issuer URL. Discovery runs at startup. Authentication cannot be disabled. |
| `PLM_OIDC_AUDIENCE` | `plm-api` | `serve` | Audience that access tokens must contain. |
| `PLM_OIDC_AUTHORIZED_PARTIES` | none | `serve` (required) | Comma-separated client ids allowed as a token's `azp`: the web client (`plm-web` in the chart). A token with an `azp` outside this list is refused with `401`. Tokens without `azp` are accepted. |
| `PLM_OIDC_CA_FILE` | empty | `serve` | PEM file with the CA certificate that signs the issuer's endpoint, for an issuer that is not publicly trusted. Empty uses the system roots. |
| `PLM_OIDC_TALAAN_CLAIM` | empty | `serve` | Optional token claim that carries the Talaan user ID. It is read only for a first link. Once a login is linked, a different value in the claim is refused with `403`. Keep it empty unless the attribute is admin-only. |
| `PLM_TALAAN_MODE` | `http` | `serve`, `worker` | `http` (Talaan API) or `mock` (fixtures). Any other value stops startup. |
| `PLM_TALAAN_URL` | none | `http` mode (required) | Base URL of the Talaan HTTP API. Must be `https://` (the bind password travels in Basic auth). `http://` stops startup unless `PLM_ALLOW_MOCKS=true`. |
| `PLM_TALAAN_USERNAME` | none | `http` mode (required) | Read-only service account for Talaan. |
| `PLM_TALAAN_PASSWORD` | none | `http` mode | Password of that account, sent as the basic-auth password. Secret. Startup validation does not check that it is set. |
| `PLM_SECRETS_KEY` | none | `serve`, `worker` | Key that seals secrets PLM stores, such as the directory bind password (ADR-0021). Format `<keyid>:<base64 of 32 bytes>`; the key ID is 1 to 64 letters, digits, dots, dashes or underscores. Secret. A malformed value stops startup. A stored `ldap` directory source stops startup when this key cannot open its password. Never log or commit the value. |
| `PLM_SECRETS_KEY_PREVIOUS` | none | `serve`, `worker` | The key before a rotation, in the same format. It only opens values; the next source update seals with `PLM_SECRETS_KEY`. Secret. Needs `PLM_SECRETS_KEY`. |
| `PLM_TALAAN_BASE_DN` | none | `http` mode (required) | Directory base distinguished name used in Talaan searches. |
| `PLM_TALAAN_CA_FILE` | empty | `http` mode | PEM file with the CA certificate that signs the Talaan endpoint. |
| `PLM_TALAAN_FIXTURES` | empty | `mock` mode | Path to a JSON fixture file. See the format below. |
| `PLM_ALLOW_MOCKS` | `false` | `mock` mode (required) | Must be exactly `true` to allow `PLM_TALAAN_MODE=mock`, `PLM_RMS_MODE=mock` and `PLM_DATA_SHARING_MODE=mock`. |
| `PLM_RMS_MODE` | `disabled` | `serve` and `worker` | `disabled` answers the resource endpoints with `503`. `mock` is the in-memory RMS port for tests and local runs; it needs `PLM_ALLOW_MOCKS=true`. No real RMS adapter exists yet. |
| `PLM_DATA_SHARING_MODE` | `disabled` | `worker` | `disabled` sends no Data Sharing notices; ended external grants are still revoked in PLM and their notices wait in the database. `mock` is the in-memory Data Sharing fake for tests and local runs; it needs `PLM_ALLOW_MOCKS=true`. No real Data Sharing adapter exists yet. |
| `PLM_OUTBOX_WEBHOOK_URLS` | empty | `worker` | Comma-separated subscriber URLs. Empty means no delivery. |
| `PLM_OUTBOX_SIGNING_SECRET` | none | `worker` | HMAC key for webhook signatures. Must be at least 32 bytes when webhook URLs are set. |
| `PLM_PROJECT_CODE_PREFIX` | `PRJ` | `serve` | Prefix of generated project codes. The resulting code must match `PREFIX-YYYY-NNNN`, so the prefix must start with an uppercase letter and be 2 to 10 characters long. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | empty | all | When set, traces are exported over OTLP/HTTP. When empty, tracing is a no-op. |
| `OTEL_EXPORTER_OTLP_CERTIFICATE` | empty | all | CA file for an `https` collector (standard OpenTelemetry variable). |

The following variables are set by the Helm chart or by test tooling, not by PLM code:

| Variable | Set by | Notes |
|---|---|---|
| `OTEL_SERVICE_NAME` | Helm chart (`plm-api`, `plm-worker`) | Read by the OpenTelemetry SDK, not by PLM source. |
| `PLM_TEST_DATABASE_URL` | test environment | Enables integration tests. The tests create and drop databases on that server. |

## Validation rules

`main.go` calls `Validate` before doing any work. An invalid configuration prints the error as a structured log entry and exits with code `2`. Runtime failures exit with code `1`.

| Command | Checks |
|---|---|
| `migrate` | `PLM_DATABASE_URL` is set. Nothing else is checked. |
| `serve` and `worker` | `PLM_DATABASE_URL` is set. `PLM_TALAAN_MODE=mock` requires `PLM_ALLOW_MOCKS=true`. `http` mode requires `PLM_TALAAN_URL`, `PLM_TALAAN_BASE_DN` and `PLM_TALAAN_USERNAME`. `PLM_RMS_MODE` is `disabled` or `mock`. `PLM_DATA_SHARING_MODE` is `disabled` or `mock`. |
| `serve` | `PLM_OIDC_ISSUER` and `PLM_OIDC_AUTHORIZED_PARTIES` are set. |
| `worker` | When `PLM_OUTBOX_WEBHOOK_URLS` is set, `PLM_OUTBOX_SIGNING_SECRET` must be at least 32 bytes. |
| `version` | No checks. Prints the build version. |

## Fixed values (not configurable)

These values are compiled into the binary. The repository provides no environment variable for them.

| Setting | Value | Where |
|---|---|---|
| Database pool size | 10 connections | `config.Load` (`DBMaxConns`) |
| Outbox polling interval | 2 seconds | `config.Load` (`WorkerInterval`) |
| Outbox metrics refresh | every 15 seconds | `cmd/plm/main.go` |
| Membership expiry check | every minute | `cmd/plm/main.go` |
| Directory reconciliation | every 15 minutes | `cmd/plm/main.go` |
| Outbox maximum retry wait | 1 hour | `bootstrap.Publisher` |
| Webhook request timeout | 10 seconds per URL | `outbox.Publisher.deliver` |
| Talaan HTTP timeout | 5 seconds | `talaan.New` |
| Talaan lookup cache | 1 minute, up to 10,000 entries | `talaan.New`, `talaan.Client.search` |
| Request body limit | 1 MiB | `transport/http/server.go` |
| HTTP timeouts | header 5 s, read 30 s, write 60 s, idle 120 s | `cmd/plm/main.go` |
| Shutdown grace | 20 seconds | `cmd/plm/main.go` |
| Idempotency key length | 128 characters | `transport/http/server.go` |

## Talaan directory settings

In `http` mode PLM sends `GET {PLM_TALAAN_URL}/api/v1/search` with the query parameters `base`, `scope`, `filter` and `attrs`, using HTTP basic authentication with `PLM_TALAAN_USERNAME` and `PLM_TALAAN_PASSWORD`. The attribute mapping is described in [Integrations](../architecture/integrations.md).

## Subject mapping

PLM never treats the Keycloak `sub` claim as a user ID. The subject is resolved in this order:

1. If `(issuer, sub)` is in the `identity_links` table, that link is the identity. The token's `preferred_username` and `PLM_OIDC_TALAAN_CLAIM` never change it. A claim that names a different directory account is refused with `403`.
2. Otherwise this is a first link. It uses `PLM_OIDC_TALAAN_CLAIM` when the token carries it as a non-empty string. If not, it looks up `preferred_username` in the directory (one lookup).
3. A directory account can be linked to one login only. A new Keycloak account that reuses a linked username or claim is refused with `403`. To recover after a Keycloak account is recreated, an administrator deletes the old `identity_links` row for that directory account. The procedure is in [Identity link removal](../operations/runbooks/identity-link-removal.md).

Relationship, organization and department are always read from the directory, never from token claims. From the token, only the platform roles on the allowlist (`plm-admin`, `plm-approver`, `plm-auditor`, `plm-security`) are honoured.

A subject that cannot be found in the directory is refused with `403` and the message that the account is not in the directory.

## Mock directory fixtures

`PLM_TALAAN_FIXTURES` points to a JSON document with three arrays. The field names come from the JSON tags of the organization types in `services/api/internal/organization/directory.go`.

```json
{
  "organizations": [{"id": "org-example-a", "name": "Example Research Organization", "active": true}],
  "departments": [{"id": "dept-example-rnd", "organization_id": "org-example-a", "name": "Research and Development", "active": true}],
  "users": [{"id": "u-alice", "username": "alice", "display_name": "Alice Example", "department_id": "dept-example-rnd", "relationship": "INTERNAL", "active": true}]
}
```

| Array | Fields |
|---|---|
| `organizations` | `id`, `name`, `active` |
| `departments` | `id`, `organization_id`, `name`, `active` |
| `users` | `id`, `username`, `display_name`, `organization_id` (optional, derived from the department when omitted), `department_id`, `relationship` (`INTERNAL`, `EXTERNAL` or `RESEARCHER`), `active` |

Rules that follow from the code:

- A project's primary department must exist and be `active: true`, or project creation fails.
- `username` is the value PLM looks up when a token has no mapping yet, so it must equal the token's `preferred_username`.
- The complete example is at `services/api/testdata/directory.example.json`.

## Chart-level configuration

The Helm chart renders most of these variables into a ConfigMap and references secrets by name. See [Configuration and secrets](../deployment/configuration-and-secrets.md) and [Helm chart](../deployment/helm.md).
