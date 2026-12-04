# Coding standards

These standards describe the conventions already used in the code. Where a rule is enforced by a tool or a test, the tool is named.

## Go

- Format with `gofmt`. CI fails on any unformatted file.
- `go vet` and `staticcheck` (v0.8.2) must pass.
- Errors that reach clients are typed with `kernel.Errf(code, ...)`. The HTTP layer maps the code to a status. Unclassified errors become `500` with no details in the response.
- Wrap infrastructure errors with context (`fmt.Errorf("...: %w", err)`) when they cross a package boundary.
- Keep the `errors.Is` and `kernel.CodeOf` checks in the layer that knows what the error means.
- Comments on exported identifiers start with the identifier name. Comments explain why, not what.

## Architecture rules

These are enforced by `tests/architecture_test.go` for inner packages and by review for the rest. See [DDD and hexagonal architecture](../architecture/ddd-and-hexagonal.md).

- Domain packages do not import application or adapter packages.
- Application packages do not import adapters, transport, platform or bootstrap.
- Domain code does not import `net/http`, `pgx`, `go-oidc`, OpenTelemetry or Prometheus.
- Define ports in the package that needs them. Implement adapters in `adapters/` packages.
- Only the composition root (`internal/bootstrap`) and `cmd/plm` know concrete adapter types.
- Business rules belong in the domain or the application service, not in handlers or SQL.

## Domain changes

- Change state only through aggregate methods. Each method validates the invariant, applies the change and records exactly one event (or none for a no-op).
- Lifecycle changes go through the transition table in `lifecycle.go`. Add new transitions there, with the approval and reason requirements.
- Events are recorded by the aggregate and written by the repository in the same transaction as the state change. Do not write events directly from handlers.
- Never delete rows that represent history. End them with a status and a time.

## Persistence

- Migrations are forward-only SQL files in `services/api/migrations/`. Name them with the next four-digit number and a short description.
- Use parameters (`$1`, `$2`) for all values. Build SQL with string concatenation only for fixed fragments, as the existing list queries do.
- Repository methods join the caller's transaction through `database.DB.Q(ctx)`. Use `UnitOfWork.Do` to start one.

## HTTP handlers

- Decode with `decode(r, &body)`, which refuses unknown fields.
- Parse identifiers with `kernel.ParseID`. Do not trust path values.
- Return `404` rather than `403` when the caller may not know that a resource exists.
- Set `ETag` on project responses. Honor `If-Match` on project writes.

## Logging and secrets

- Log with the structured logger (`slog`). Include the correlation ID.
- Never log tokens, passwords, signing keys or full request bodies.
- Do not add secret values to configuration files, examples, fixtures or documentation.

## Documentation

- Documentation must match the code. When behaviour, configuration, endpoints, metrics or chart values change, update the page in the same change.
- Commands in documentation must be ones the repository supports. Do not describe a Makefile target that does not exist.
- Use placeholders for hosts and IDs: `plm.example.org`, `keycloak.example.org`, `talaan.example.org`, `<choose-a-local-password>`.
- Mark specified-but-missing behaviour with the admonition `Not implemented yet` and a backlog reference.
- Do not link from documentation to files outside the `docs/` directory. Name the file in code formatting instead.
- Do not use acronyms without a first expansion on the page where they appear first, except those in the [glossary](../product/domain-glossary.md).

## Helm

- Do not hard-code environment values in templates. Put defaults in `values.yaml` and validation in `values.schema.json`.
- Never render a Secret from the chart. Reference existing Secrets by name.
- The `latest` image tag is rejected at render time. Keep it that way.
