# Testing status

How to run the tests is in [development/testing](development/testing.md). This page records which
layers exist and what has actually been run.

| Layer | Where | What it proves |
|---|---|---|
| Domain unit tests | `services/api/internal/*/domain/*_test.go` | Lifecycle transitions, invariants, membership and participation rules |
| Integration tests | `services/api/tests/*_test.go` against PostgreSQL 17 | Acceptance criteria end to end through HTTP: lifecycle, approvals and SoD, membership, participation, idempotency, ETags, history, journal integrity, reconciliation, resource requests and RMS drift (RMS mock) |
| Architecture test | `services/api/tests/architecture_test.go` | Inner layers never import adapters, transport, SQL, HTTP or telemetry |
| OpenAPI contract | `services/api/tests/openapi_test.go`, Redocly lint | Every route is documented; schema keys match Go JSON tags; error codes and statuses match |
| Talaan contract | `services/api/tests/talaan_contract_test.go` (opt-in) | The real adapter against a live Talaan |
| Migration idempotence | CI job | A second `plm migrate` changes nothing |
| Web | `apps/web` (Vitest, Testing Library) | API client errors, token refresh, lifecycle actions, availability hints |
| Chart | CI: `helm lint`, `helm template` and kubeconform on every values file | Renders valid Kubernetes 1.36 objects |
| Docs | CI: `mkdocs build --strict` | No broken links or nav entries |

## Last local results (2026-12-05)

- `go vet ./...` and `go test -race ./...`: pass. Includes the participation regression test for the
  code-review fixes, which fails when either fix is reverted.
- Talaan contract test: pass against the live directory.
- `pnpm lint`, `typecheck`, `test` (27 tests), `build`: pass.
- `helm lint` and kubeconform on all values files: pass.
- `mkdocs build --strict` (mkdocs-material 9.8.2): pass.
- Redocly lint: valid, with 10 warnings (unused components, missing tag descriptions).

## Not yet covered

- Browser end-to-end tests (Playwright) and automated accessibility checks.
- Live Keycloak login through the web app.
- Load and performance tests (BACKLOG OPS-4).
- `staticcheck` runs in CI only.
