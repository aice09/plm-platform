# Prerequisites

## Audience

Developers who build or run the PLM API and worker locally, and engineers who validate the documentation or the Helm chart.

## Required for the API and worker

| Tool | Version | Source of the version |
|---|---|---|
| Go | 1.27 | `services/api/go.mod` (`go 1.27`) and the `ARG GO_VERSION` in `services/api/Dockerfile` |
| PostgreSQL | 17 | the `postgres:17` service image in `.github/workflows/ci.yml` |
| Container runtime | Docker or Podman | used only to run PostgreSQL locally |
| Git | any current version | repository checkout |

PostgreSQL needs permission to create the `btree_gist` extension. The first migration runs `CREATE EXTENSION IF NOT EXISTS btree_gist`. PostgreSQL 13 and later treat it as a trusted extension, so a database owner can create it. If your role cannot, ask the database owner to install it before you run `migrate`.

## Required to run `serve`

- An OpenID Connect issuer (Keycloak in the target environment) that `serve` can reach at startup. `serve` performs OIDC discovery before it listens, so a missing or unreachable issuer stops the process with `oidc discovery` as the error.
- Access tokens whose `aud` claim contains the configured audience (default `plm-api`) and whose `iss` claim equals the configured issuer.

The repository does not contain a local identity provider. Running `serve` locally therefore needs an issuer you already operate.

## Required to run the worker

- PostgreSQL and directory settings (see [Configuration](configuration.md)). The worker does not run OIDC discovery.

## Required to build or check documentation

| Tool | Version | Notes |
|---|---|---|
| Python | 3.13 | the version the CI `docs` job uses |
| MkDocs | 1.6.1 | pinned in `requirements-docs.txt` |
| mkdocs-material | 9.8.2 | pinned in `requirements-docs.txt` |

Alternatively use the container image `squidfunk/mkdocs-material:9.8.2`, which matches the pinned version. See the section "Build the documentation site" in [Local development](local-development.md).

## Required for Helm work

| Tool | Version | Notes |
|---|---|---|
| Helm | v3.17.3 | pinned in the CI `helm` job |
| kubeconform | v0.8.0 | checksum-verified in CI; used with Kubernetes 1.36.0 schemas |

## Optional quality tools (as pinned in CI)

- `staticcheck` v0.8.2
- `govulncheck` v1.10.0

## Not available in this repository

- The web frontend in `apps/web/` (Next.js). Its package manifest, lockfile and Dockerfile are in the repository. These pages do not give frontend setup steps; the CI expectations are in [Development: testing](../development/testing.md).
- A `Makefile`. Commands in these pages are written out in full.

## Related

- [Local development](local-development.md)
- [Configuration](configuration.md)
