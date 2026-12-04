# Testing

This page describes the test layers that exist in the repository and the CI jobs that run them. It records what the repository contains. It does not record results: check the CI run for the commit you are assessing.

## Test layers

| Layer | Location | How it runs | Needs |
|---|---|---|---|
| Domain unit tests | `services/api/internal/project/domain/project_test.go`, `services/api/internal/membership/domain/membership_test.go` | `go test ./internal/...` | Nothing else |
| Architecture rule | `services/api/tests/architecture_test.go` (`TestHexagonalDependencyRule`) | Runs `go list`; needs the Go toolchain | Nothing else |
| Integration tests | `services/api/tests/integration_test.go` | Skipped unless `PLM_TEST_DATABASE_URL` is set | A disposable PostgreSQL server |
| Migration idempotence | CI job `migrations` | Applies migrations twice and diffs schema dumps | PostgreSQL 17 service |
| OpenAPI lint | CI job `openapi` | Redocly lint of `services/api/api/openapi.yaml` | `services/api/tests/openapi_test.go` (routes and error codes against the router) |
| Helm lint and render | CI job `helm` | `helm lint --strict` and `helm template` for default values and every file in `deploy/helm/plm/ci/`, then kubeconform | Helm v3.17.3, kubeconform v0.8.0 |
| Documentation build | CI job `docs` | `mkdocs build --strict` | Pinned MkDocs packages |
| Security scans | CI job `security` | `govulncheck`, `pnpm audit`, `gitleaks`, Trivy filesystem scan | Tools as pinned in CI |
| Image scan | CI job `images` | Docker build of the API image and the web image, Trivy critical scan (the web build is not verified in this documentation pass) | Docker Buildx |

Not present yet: end-to-end tests, load tests, workflow recovery tests, contract tests against Talaan, Keycloak or RMS, and dashboard tests. see BACKLOG

## Running the Go tests locally

Unit tests need no services:

```bash
cd services/api
go test -count=1 ./internal/...
```

Integration tests need a PostgreSQL server that you can afford to lose:

```bash
cd services/api
export PLM_TEST_DATABASE_URL='postgres://plm:<local-password>@localhost:5432/plm?sslmode=disable'
go test -race -count=1 ./...
```

!!! warning "The integration tests create and drop databases"
    For each test the helper runs `CREATE DATABASE plm_it_<timestamp>` on the server named in `PLM_TEST_DATABASE_URL`, migrates it, and at the end runs `DROP DATABASE ... WITH (FORCE)`. Point the variable only at a disposable server. Never at a shared or production server.

The integration tests use a generated RSA key, a local OIDC verifier and the mock directory. They do not contact Keycloak or Talaan.

The CI `go` job runs the following, in order, from `services/api`: `gofmt -l .` (must print nothing), `go mod verify`, `go vet ./...`, `staticcheck ./...` (v0.8.2), and `go test -race -count=1 ./...` with a PostgreSQL 17 service.

## What the tests assert

The integration tests are named after the acceptance scenarios they cover. See [Acceptance criteria](../product/acceptance-criteria.md) for the mapping. In brief:

- `TestProjectLifecycleThroughGovernance`: creation, provenance, governed approval, manager handover, governed closure, point-in-time reads, journal integrity, append-only triggers, outbox rows.
- `TestMembershipAndIsolation`: department membership alone grants nothing, one person in several projects, contributor limits, external collaborators with sponsor and approval, expiry event, membership at a past instant.
- `TestIdempotencyAndTokens`: idempotent creation, key reuse, token failures, identity link, optimistic concurrency.
- `TestDepartmentDissolution`: drift detection, one finding per run, no ownership rewrite.

## Running the Helm checks locally

From the repository root, using the versions pinned in CI:

```bash
helm lint deploy/helm/plm --strict --kube-version 1.36.0
for f in deploy/helm/plm/ci/*.yaml; do
  helm lint deploy/helm/plm --strict --kube-version 1.36.0 -f "$f"
done
mkdir -p ~/plm-render
helm template plm deploy/helm/plm --namespace plm --kube-version 1.36.0 > ~/plm-render/render-default.yaml
kubeconform -strict -summary -ignore-missing-schemas -kubernetes-version 1.36.0 ~/plm-render/render-default.yaml
```

The example writes to a directory in your home folder because `/tmp` may be a small tmpfs on some systems.

## Documentation checks

See the section "Build the documentation site" in [Local development](../getting-started/local-development.md). The build must finish with zero warnings in strict mode.

## Known gaps in the CI pipeline

- The `web` job expects `apps/web/package.json` and `apps/web/pnpm-lock.yaml`. Both are committed. The job has not been run in this documentation pass.
- The `openapi` job lints `services/api/api/openapi.yaml`, which is committed. The lint result is not verified here.
- The `images` job builds `apps/web/Dockerfile`. Its result is not verified here.

These are tracked as backlog items. see BACKLOG
