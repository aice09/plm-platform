# Runbook: identity link removal

**Symptoms:** a Keycloak account was recreated or retired, and the stored link in `identity_links` still points at the old login. The new login is refused with a second-link `403` (see [Second-link refusal](second-link-refusal.md)).

**Audience:** the owner (approves), an administrator with database access (runs the statements), and the on-call operator (verifies).

**Approval:** Owner decision. The repository defines no approver and no endpoint for this change, and PLM does not check approval for it. Record the owner's approval in the ticket before running anything. Recommended: the approver is not the person who asked for the change. The operator does not decide whether a link is stale.

**Scope:** this is a manual SQL procedure. There is no API endpoint (SEC-41). Do not add an endpoint as part of this change.

## Facts that shape the procedure

- The table is `identity_links` with columns `issuer`, `subject`, `talaan_user_id`, `username`, `created_at` and `last_seen_at`. The primary key is `(issuer, subject)`. There is no `id` column (`services/api/migrations/0001_core.sql`).
- `talaan_user_id` is not unique. The index `identity_links_user_idx` is not a unique index. The rule "one login per directory account" is enforced only by the API at first link (`link()` in `services/api/internal/identity/adapters/oidc/oidc.go`).
- No database trigger protects `identity_links`. A `DELETE` succeeds, and the database writes no audit row.
- After the row is removed, the next sign-in of that Keycloak login is a first link again. It uses the trusted claim if the token has one, otherwise a directory lookup of `preferred_username` (`oidc.go`, `resolve()` and `firstLinkTarget()`). If the old Keycloak account can still sign in, it may link first instead of the new one. So disable or delete the old account before removing the row.

## Prerequisites

1. The cause is confirmed as a stale link: the steps in [Second-link refusal](second-link-refusal.md), Check, are done, and the row's `last_seen_at` is old or its Keycloak account is gone.
2. The old Keycloak account is disabled or deleted. Check this in the Keycloak administration console (outside this repository).
3. The owner has approved the removal in the ticket, and the ticket names the Keycloak `issuer` and `subject`, and the directory account.
4. The new login belongs to the intended person, and that person is ready to sign in.
5. You have database access that can run `DELETE` and `INSERT` on `identity_links` and `admin_audit`. The role is an Owner decision. Use a role that is not the application's runtime role.

## Procedure

1. Read the row to be removed and keep the output with the ticket. Replace the placeholders. Use the values from the ticket; do not guess them.

    ```sql
    SELECT issuer, subject, talaan_user_id, username, created_at, last_seen_at
    FROM identity_links
    WHERE issuer = '<issuer>'
      AND subject = '<keycloak-subject>';
    ```

    Expect one row. Zero rows means the link is already gone: stop and report it. If `talaan_user_id` is not the directory account in the ticket, stop and escalate.

2. Remove the row and write the audit row in one transaction. The audit row is the proposed record of this change, see the section "Audit" below. The `DELETE` must match the row from step 1 on all three keys.

    ```sql
    BEGIN;

    DELETE FROM identity_links
    WHERE issuer = '<issuer>'
      AND subject = '<keycloak-subject>'
      AND talaan_user_id = '<talaan-user-id>';
    -- Expect: DELETE 1. Any other result: run ROLLBACK and stop.

    INSERT INTO admin_audit (occurred_at, actor, action, target, reason, before_state, after_state, correlation_id)
    VALUES (
      now(),
      '{"service": "manual-sql", "user_id": "<operator-talaan-user-id>"}'::jsonb,
      'identity_link.remove',
      'identity_links:<issuer>|<keycloak-subject>',
      '<ticket id>: <reason for removal>',
      '{"talaan_user_id": "<talaan-user-id>", "username": "<username>", "created_at": "<created_at>", "last_seen_at": "<last_seen_at>"}'::jsonb,
      NULL,
      ''
    );

    COMMIT;
    ```

    The `actor` object uses the fields of the application's audit actor (`user_id`, `org_id`, `department_id`, `service`). Use the operator's own Talaan user ID if they have one; otherwise keep `service` set to identify the manual change.

3. Verify the removal (read-only):

    ```sql
    SELECT count(*) FROM identity_links
    WHERE issuer = '<issuer>' AND subject = '<keycloak-subject>';   -- expect 0
    ```

4. Ask the owner to have the intended person sign in. After that sign-in, check the new row (read-only):

    ```sql
    SELECT issuer, subject, talaan_user_id, username, created_at, last_seen_at
    FROM identity_links
    WHERE talaan_user_id = '<talaan-user-id>';
    ```

    Expect one row, with the new `subject`. If the row links the wrong directory account, stop and escalate. Do not edit the row with `UPDATE`. Use the rollback below, then repeat with the right account.

## Expected result

- `DELETE 1` in step 2, and one new `admin_audit` row with `action` `identity_link.remove`.
- The intended person signs in and `GET /v1/me` returns the intended `user_id` with status `200`.
- The second-link `403` no longer appears for that person's requests.

## Audit

- The removal is not audited by the application, because the change is made in SQL and no code path runs. The `admin_audit` row in step 2 is the proposed record. The action name `identity_link.remove` is a proposal. Owner decision: confirm the action name, and whether the manual insert is the record of choice.
- The manual insert is a stopgap. The hash chain planned for `admin_audit` (SEC-12, AUD-2) will change the shape of that table and will need this procedure updated. Until then, a manual row is not chained.
- `admin_audit` is append-only. Triggers refuse `UPDATE`, `DELETE` and `TRUNCATE` (`0005_governance_matrix.sql`). A mistake in the record is corrected by a new row, not by editing the old one.
- The ticket keeps the `SELECT` output from step 1, the owner's approval, and the `correlation_id` values of the refused and the successful sign-ins.
- Review: the owner reviews the `identity_link.remove` rows periodically. Owner decision: cadence and reviewer.

## Troubleshooting

| Symptom | Cause | Action |
|---|---|---|
| Step 1 returns no row | The link was already removed, or the key is wrong | Compare with the ticket. Do not run `DELETE`. |
| `DELETE` returns `DELETE 0` or more than 1 | The key does not match the row, or the row changed | Run `ROLLBACK`. Re-read the row and escalate. |
| After removal the old Keycloak login signs in and links to the directory account | The old account was still enabled | Disable or delete the old account. Then use the rollback below if the wrong login now holds the link. |
| The new login is still refused with the second-link `403` | Another row still names the directory account | Run the query in step 4 using `talaan_user_id`. Escalate. Do not delete another row without a new approval. |

## Rollback

Use this only if the removal was wrong and the directory account has no link now. Check first:

```sql
SELECT issuer, subject, talaan_user_id, username, created_at, last_seen_at
FROM identity_links
WHERE talaan_user_id = '<talaan-user-id>';
```

If the query returns no row, restore the row from the before-state recorded in step 1, in one transaction with an audit row:

```sql
BEGIN;

INSERT INTO identity_links (issuer, subject, talaan_user_id, username, created_at, last_seen_at)
VALUES ('<issuer>', '<keycloak-subject>', '<talaan-user-id>', '<username>', '<created_at>', '<last_seen_at>');

INSERT INTO admin_audit (occurred_at, actor, action, target, reason, before_state, after_state, correlation_id)
VALUES (now(), '{"service": "manual-sql", "user_id": "<operator-talaan-user-id>"}'::jsonb,
        'identity_link.restore', 'identity_links:<issuer>|<keycloak-subject>',
        '<ticket id>: <reason for restore>', NULL, NULL, '');

COMMIT;
```

If the query returns a row, stop. Do not insert a second row for the same directory account. Escalate to the owner.

## References

- [Second-link refusal](second-link-refusal.md)
- [Troubleshooting](../troubleshooting.md), Authentication section
- [Configuration](../../getting-started/configuration.md), Subject mapping
- [Backup and restore](../backup-and-restore.md), identity links
- [Decision log](../../DECISIONS.md), ADR-0004 and ADR-0017
