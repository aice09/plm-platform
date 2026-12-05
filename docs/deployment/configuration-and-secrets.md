# Configuration and secrets

Configuration reaches the application as environment variables. The Helm chart renders non-secret values into ConfigMaps and reads secret values from Secrets that already exist in the namespace. This page lists which items are secret and how they are referenced. It contains no values.

## Non-secret configuration

The API and worker share the ConfigMap `<fullname>-api`, rendered from `values.yaml`. The web frontend has `<fullname>-web`.

| Variable | Source value |
|---|---|
| `PLM_HTTP_ADDR` | `api.port` (rendered as `:<port>`) |
| `PLM_ADMIN_ADDR` | `api.adminPort` (rendered as `:<port>`) |
| `PLM_LOG_LEVEL` | `app.logLevel` |
| `PLM_RATE_LIMIT_PER_SECOND`, `PLM_RATE_LIMIT_BURST` | `api.rateLimit.perSecond`, `api.rateLimit.burst` |
| `PLM_PROJECT_CODE_PREFIX` | `app.projectCodePrefix` |
| `PLM_OIDC_ISSUER`, `PLM_OIDC_AUDIENCE`, `PLM_OIDC_AUTHORIZED_PARTIES`, `PLM_OIDC_TALAAN_CLAIM` | `oidc.*` (`authorizedParties` falls back to `web.keycloak.clientId`) |
| `PLM_TALAAN_MODE`, `PLM_ALLOW_MOCKS`, `PLM_TALAAN_URL`, `PLM_TALAAN_USERNAME`, `PLM_TALAAN_BASE_DN` | `talaan.*` |
| `PLM_DIRECTORY_SYNC_INTERVAL` (worker only; `10m` by default; the server accepts any duration up to `15m`, the chart allows whole minutes from `1m` to `15m`, ADR-0021) | `worker.directorySyncInterval` |
| `PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT` (worker only; `50` by default, 1 to 100) | `worker.directorySyncMaxRemovedPercent` |
| `PLM_OIDC_CA_FILE` (API), `NODE_EXTRA_CA_CERTS` (web) | `/etc/plm/oidc/ca.crt`, when `oidc.caConfigMap` is set |
| `PLM_TALAAN_CA_FILE` | Set to `/etc/plm/talaan/ca.crt` when `talaan.caConfigMap` is set |
| `PLM_OUTBOX_WEBHOOK_URLS` | `outbox.webhookUrls`, comma-separated |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `otel.endpoint`, when set |
| `OTEL_EXPORTER_OTLP_CERTIFICATE` | `/etc/plm/otel/ca.crt`, when `otel.caConfigMap` is set |
| `OTEL_SERVICE_NAME` | Set in the Deployment: `plm-api` or `plm-worker` |

The web ConfigMap sets `PLM_API_URL`, `AUTH_URL` (when `web.publicUrl` is set), `AUTH_KEYCLOAK_ISSUER` and `AUTH_KEYCLOAK_ID`.

Sign-out ends the Keycloak session too. It redirects to the issuer's discovered `end_session_endpoint` with `post_logout_redirect_uri` set to the origin of `AUTH_URL` (with a trailing `/`). The `plm-web` client in Keycloak must list that URI under "Valid post logout redirect URIs". Without `web.publicUrl`, sign-out is local only. The web refreshes tokens per request without serializing concurrent refreshes, so keep Keycloak's "Revoke Refresh Token" off for the realm (the default); with it on, two concurrent refreshes can force a new sign-in.

## Secret items

| Variable | Secret (default name) | Key (default) | Used by |
|---|---|---|---|
| `PLM_DATABASE_URL` | `plm-api-secrets` | `database-url` | API, worker, migration Job |
| `PLM_OUTBOX_SIGNING_SECRET` | `plm-api-secrets` | `outbox-signing-secret` | API, worker |
| `PLM_TALAAN_PASSWORD` | `plm-api-secrets` | `talaan-password` | API, worker, only when `talaan.mode` is `http` |
| `PLM_SECRETS_KEY` | `plm-api-secrets` | `secretsKey` (unset by default) | API, worker; set it before a directory source of mode `ldap` is stored (ADR-0021) |
| `PLM_SECRETS_KEY_PREVIOUS` | `plm-api-secrets` | `secretsKeyPrevious` (unset by default) | API, worker; only during a key rotation |
| `AUTH_SECRET` | `plm-web-secrets` | `auth-secret` | web |
| `AUTH_KEYCLOAK_SECRET` | `plm-web-secrets` | `keycloak-secret` | web |

The names and keys are configurable under `secrets.api` and `secrets.web`.

Requirements that follow from the code:

- `PLM_OUTBOX_SIGNING_SECRET` must be at least 32 bytes when webhook URLs are configured. The worker refuses to start otherwise. The chart always injects the variable, so the Secret must contain the key even when no webhooks are set.
- `PLM_DATABASE_URL` is a PostgreSQL connection string. It contains the database password. Store it only in the Secret.
- The API derives the approval queue cursor key from that password (SEC-33), so `plm serve` refuses a URL without one. Rotating the database password makes the queue cursors handed out before the rotation invalid (`422`); the queue then restarts from its first page.
- The chart injects `PLM_TALAAN_PASSWORD` only in `http` mode.
- `PLM_SECRETS_KEY` has the form `<keyid>:<base64 of 32 random bytes>`. The key ID is 1 to 64 letters, digits, dots, dashes or underscores; it is stored with each sealed value, so a rotated key can still open old values. Generate the key with a cryptographic random source and never reuse a key across environments. The server and the worker refuse to start when the value is malformed, and when a stored `ldap` directory source cannot be opened with the configured keys. Without a stored `ldap` source, the key may be absent.
- Rotation: move the current key to `PLM_SECRETS_KEY_PREVIOUS`, put the new key in `PLM_SECRETS_KEY`, and restart. The previous key only opens values. The next `PUT /v1/admin/directory/source` that omits `bind_password` seals the stored password again under the new key. Remove `PLM_SECRETS_KEY_PREVIOUS` only after that `PUT`: if an `ldap` source is still sealed under the old key, the server and worker refuse to start. If the old key is already gone, recover by restoring it as `PLM_SECRETS_KEY_PREVIOUS`; a `PUT` without `bind_password` then answers `422` (the stored password cannot be opened) until `bind_password` is sent again.
- The start-up check reads the `directory_source` table, which migration `0013` creates. With `migration.enabled=false`, apply the migrations before starting the new release, or the server and worker stop at start-up.
- Disaster recovery: a database dump holds only ciphertext. Restore the key from its own Secret backup, kept apart from the database backup, before the server starts. With an `ldap` source and no key that opens the stored password, the server and worker refuse to start, so the key must come back first.
- Key lost: the stored password cannot be opened. Until the key is restored, the `ldap` source cannot run and the release does not start. Recovery is then an operator action recorded in an incident (for example, the stored row is replaced); it is not a routine step. A `PUT` that sends `bind_password` seals a new password under the current key.

## How the chart refers to secrets

- The chart renders no Secret resources. Its `secret-reference` template fails the render when `secrets.api.existingSecret` is empty, and when `secrets.web.existingSecret` is empty while the web component is enabled.
- Values reference the Secret by name and key with `secretKeyRef`.
- The creation mechanism (External Secrets, Sealed Secrets or a manual Secret) is chosen by the environment. Keep it out of this repository.

## Rotation

- The Deployments carry a checksum of the non-secret ConfigMap only. A change to a Secret does not restart pods on its own. Restart the Deployments after rotating a value, for example with `kubectl -n <namespace> rollout restart deployment/<release>-api deployment/<release>-worker`.
- Environment variables are read when a container starts, so a restart is required for the new value to take effect.
- Rotating `PLM_OUTBOX_SIGNING_SECRET` changes the signature on new deliveries. Subscribers must accept the new key before the switch.
- Rotating the database password: update the connection string in the Secret, then restart the API and worker. The migration Job reads the Secret when it starts, so it uses the new value on its next sync.

## Local files

- `.gitignore` excludes `.env` and `.env.*` (except `.env.example`), `*.pem`, `*.key`, `kubeconfig*` and `values-local*.yaml`.
- Local development uses shell environment variables. See [Local development](../getting-started/local-development.md).

## Not implemented yet

!!! warning "Not implemented yet"
    Automated secret rotation, a secret-manager integration inside the repository, and certificate rotation procedures are not implemented. see BACKLOG
