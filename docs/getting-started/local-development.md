# Local development

This page starts PLM against a throwaway PostgreSQL database and a mock directory. Read [Prerequisites](prerequisites.md) first.

!!! warning "Mock directory is for local use only"
    `PLM_TALAAN_MODE=mock` requires `PLM_ALLOW_MOCKS=true`. The server refuses the mock in any other configuration, and the chart renders `allowMocks: false` by default. Never point a deployed environment at the mock.

## 1. Start PostgreSQL

Use a disposable container. The user name and database name match the CI service; choose your own local password.

```bash
docker run --rm -d --name plm-pg \
  -e POSTGRES_USER=plm \
  -e POSTGRES_PASSWORD=<choose-a-local-password> \
  -e POSTGRES_DB=plm \
  -p 5432:5432 \
  postgres:17
```

Podman users can run the same arguments with `podman run`.

## 2. Set the database URL

```bash
export PLM_DATABASE_URL='postgres://plm:<choose-a-local-password>@localhost:5432/plm?sslmode=disable'
```

## 3. Apply migrations

Run from `services/api`:

```bash
cd services/api
go run ./cmd/plm migrate
```

Expected result: a line `migration applied` for each file in `services/api/migrations` (`0001_core`, `0002_directory_drift`, `0003_participation_cross_org`, `0004_finance`, `0005_governance_matrix`, `0006_rms`) on the first run, and `migrations done` with `applied` equal to `6`. Running the command again applies nothing and reports `applied` equal to `0`.

## 4. Use the mock directory

Set the mock mode and the fixture file. The fixture format is described in the section "Mock directory fixtures" of [Configuration](configuration.md). The repository includes an example at `services/api/testdata/directory.example.json`.

```bash
export PLM_TALAAN_MODE=mock
export PLM_ALLOW_MOCKS=true
export PLM_TALAAN_FIXTURES="$PWD/testdata/directory.example.json"
```

Without `PLM_TALAAN_FIXTURES` the mock directory is empty and every caller receives `403` because the account is not in the directory.

## 5. Start the API

`serve` requires an OIDC issuer. Set it to an issuer you operate:

```bash
export PLM_OIDC_ISSUER='https://keycloak.example.org/realms/plm'
export PLM_OIDC_AUDIENCE='plm-api'
go run ./cmd/plm serve
```

The public API listens on `:8080` and the admin server on `:9090` by default. The admin server provides `GET /livez`, `GET /readyz` and `GET /metrics`.

```bash
curl -s localhost:9090/livez
curl -s localhost:9090/readyz
```

Expected result: `ok` and `ready`. `readyz` returns `503` with `not ready` when PostgreSQL cannot be pinged.

Every `/v1` endpoint requires a bearer token. Obtaining a token from your issuer is outside this repository. The token must carry the audience and issuer above, the `preferred_username` of a user in the fixture file, and optional `plm-*` realm roles described in [Security](../architecture/security.md).

## 6. Start the worker (optional locally)

The worker runs the outbox publisher, membership expiry and directory reconciliation. It does not need an OIDC issuer.

```bash
go run ./cmd/plm worker
```

Expected result: a JSON log line with `msg` set to `worker started`. Without webhook URLs the outbox marks events as delivered without sending anything (see [Outbox backlog](../operations/runbooks/outbox-backlog.md)).

## 7. Check the version

```bash
go run ./cmd/plm version
```

The default output is `dev`. Release builds set the value with `-ldflags "-X main.version=..."`, as the Dockerfile does.

## Run the tests

Unit tests in `services/api/internal` need no database. Integration tests in `services/api/tests` skip unless `PLM_TEST_DATABASE_URL` is set. See [Testing](../development/testing.md) before pointing that variable at a server, because the tests create and drop databases on it.

## Build the documentation site

Using the container image that matches the pinned version (run from the repository root):

```bash
mkdir -p "$HOME/.cache/plm-site"
docker run --rm \
  -v "$PWD:/docs:ro" \
  -v "$HOME/.cache/plm-site:/out" \
  squidfunk/mkdocs-material:9.8.2 build --strict -d /out
```

Or with a local Python environment:

```bash
pip install -r requirements-docs.txt
mkdocs build --strict
```

Use `mkdocs serve` for a live preview. There is no Makefile target for these commands.

## Troubleshooting

See [Troubleshooting](../operations/troubleshooting.md) for startup errors and their exit codes.
