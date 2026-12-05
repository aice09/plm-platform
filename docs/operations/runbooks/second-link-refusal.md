# Runbook: second-link refusal

**Symptoms:** a user reports that sign-in to PLM fails after a Keycloak account was recreated, or an API call returns `403` `forbidden` with a message about a directory account that is already linked to another login.

**Audience:** the on-call operator (read-only investigation) and an administrator of the directory data who decides on the stale link. **Approval:** the removal of a stale link is decided by the owner, see [Identity link removal](identity-link-removal.md). This runbook only identifies the cause.

## What the refusal is

The API links each Keycloak login `(issuer, subject)` to one Talaan directory account in the `identity_links` table (ADR-0004). A directory account may have only one linked login. When a login that is not yet linked asks for a directory account that already has another login, the API refuses it. The code is `link()` in `services/api/internal/identity/adapters/oidc/oidc.go`:

- The refusal is `403` with `code` `forbidden` and the message `this directory account is already linked to another login; an administrator must remove the old link`.
- The refusal happens inside a transaction. Nothing is written: no `identity_links` row, no journal event and no `admin_audit` row.
- The refusal repeats on every request from that login until the conflicting row is removed. PLM keeps no session state, so nothing else needs clearing.

Other `403` responses from the same sign-in path use the same `code`, and only the message tells them apart:

| Message (body of the `403`) | Cause | Code location |
|---|---|---|
| `this directory account is already linked to another login; ...` | Second-link refusal (this runbook) | `oidc.go`, `link()` |
| `your login is linked to another directory account` | The token's trusted claim names a different directory account than the stored link | `oidc.go`, `resolve()` |
| `your account is not in the directory` | No directory account for the username or claim | `oidc.go`, `Authenticate()` and `firstLinkTarget()` |
| `token has no username to map to the directory` | First login without a username or trusted claim | `oidc.go`, `firstLinkTarget()` |

## What it looks like in the logs

The API writes one JSON line per request to standard output (`slog`, message `http`). A refusal is an ordinary access line with status `403`:

```json
{"level":"INFO","msg":"http","method":"GET","route":"GET /v1/me","status":403,"duration_ms":12,"correlation_id":"<id>"}
```

The example is illustrative; the field names come from `services/api/internal/transport/http/server.go`.

What the logs do not show:

- The refusal message is not logged. Only the response body carries it.
- There is no warning or error line for a `403`. The `request failed` line is written only for `500` responses.
- The access line has no user, subject or username field. Find the user through the correlation ID, not by name.
- No alert fires. The chart's `PrometheusRule` has no rule for `403` responses. The metric `plm_http_requests_total` has the labels `route`, `method` and `code`, so every `403` is counted but not classified:

```promql
sum by (route) (increase(plm_http_requests_total{code="403"}[1h]))
```

## Check

1. Get the correlation ID. It is in the `X-Correlation-ID` response header and in the body field `error.correlation_id`. The client may also send its own `X-Correlation-ID` (up to 64 characters), which the API echoes.
2. Ask the user for the `message` text from the body. Do not ask for the token. If the message is not the second-link text in the table above, this runbook does not apply.
3. Find the access line in the API logs for that correlation ID. Expect one `http` line with `"status":403`. Read the `route` to see which call was refused.
4. Decode the failing token's claims in a safe tool, without verifying the signature, and note `iss`, `sub` and `preferred_username`. Do not write the token into a ticket.
5. Find the existing link for the directory account. The `username` column holds the `preferred_username` from the login that created the link. Read-only query:

    ```sql
    SELECT issuer, subject, talaan_user_id, username, created_at, last_seen_at
    FROM identity_links
    WHERE username = '<preferred_username>';
    ```

    The directory account's Talaan ID (`talaan_user_id`) can be read from the same query. To check the other rows for that directory account, use `WHERE talaan_user_id = '<talaan_user_id>'`.

6. Interpret the row:
    - `last_seen_at` is recent and the stored `subject` is the login of an active person. Two logins claim one person. Do not remove the row. Escalate to the owner.
    - `last_seen_at` is old, or the stored `subject` belongs to a Keycloak account that was deleted or disabled. The row is stale, and the refusal is the expected result of a recreated account. Continue with [Identity link removal](identity-link-removal.md) after the owner decides.

Keycloak accounts are inspected in the Keycloak administration console. That check is outside this repository and needs a Keycloak administrator.

## Verify

- After the owner's decision, the refused user signs in again and gets `200` on `GET /v1/me`, with `user_id` equal to the intended directory account. Check that the new `identity_links` row exists for the new `subject`.
- The `403` with the second-link message no longer appears for that user's correlation IDs.

## Known residual risk (SEC-37, still open)

A first login by username links without any refusal. If an administrator creates a directory account whose `uid` matches a Keycloak username before the owner signs in, the first login is linked to that account (`firstLinkTarget()` in `oidc.go`, ADR-0004 step 2). No `403` is logged and no alert fires. The only trace is the new `identity_links` row. Review recent rows on a schedule decided by the owner:

```sql
SELECT issuer, subject, talaan_user_id, username, created_at, last_seen_at
FROM identity_links
ORDER BY created_at DESC
LIMIT 50;
```

Owner decision: the review cadence, the reviewer, and whether to add a metric or log-based alert for `403` responses from the sign-in path. The code has no such alert today.

## Rollback and recovery

This runbook makes no change. If an earlier removal was wrong, follow the rollback part of [Identity link removal](identity-link-removal.md).

## References

- [Identity link removal](identity-link-removal.md)
- [Troubleshooting](../troubleshooting.md), Authentication section
- [Configuration](../../getting-started/configuration.md), Subject mapping
- [Decision log](../../DECISIONS.md), ADR-0004
- [Security](../../architecture/security.md), Subject identity
