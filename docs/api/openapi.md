# OpenAPI contract

The API contract is the OpenAPI document at `services/api/api/openapi.yaml` in the repository. This page explains how it is used. Read the file for schemas and parameters; this page does not copy them.

## Status

| Item | Status |
|---|---|
| OpenAPI document | Being written. Not yet present. |
| Lint in CI | The `openapi` job runs `@redocly/cli@2.87.0 lint services/api/api/openapi.yaml`. |
| Contract tests against the server | Not implemented yet. see BACKLOG |
| Generated client | Not implemented yet. see BACKLOG |

## Until the contract is committed

Use [API overview](overview.md) as the reference. It lists the endpoints the server implements today, with the error codes and headers. Where the OpenAPI document and the server differ, the server behaviour is the one this documentation describes, and the difference is a defect to resolve.

## When the contract is committed

- Keep the OpenAPI document and the handlers in `services/api/internal/transport/http/handlers.go` in step. A change to one needs a change to the other in the same pull request.
- The CI lint must pass before merge (see [Testing](../development/testing.md)).
- Update this page only to point at the final path and any new generation steps.
