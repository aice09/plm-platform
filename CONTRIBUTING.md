# Contributing

The full contributor guide is [Contributing](docs/development/contributing.md). This file summarizes the rules that apply to every change.

## Before you start

- Read the [coding standards](docs/development/coding-standards.md) and the [testing guide](docs/development/testing.md).
- Documentation must match the code. If you change configuration, endpoints, metrics, alerts, migrations or chart values, update the related pages in `docs/` in the same change.
- A feature that is specified but not built is documented with a "Not implemented yet" note that points to [BACKLOG](docs/BACKLOG.md). Do not describe unbuilt behaviour as available.

## Changes

- Keep a change to one concern. Migrations are forward-only: never edit a migration that has been applied; add a new numbered file.
- Do not commit secrets, credentials, real hostnames, IP addresses or cluster names. Use the example names in the documentation (`plm.example.org`, `keycloak.example.org`, `talaan.example.org`).
- Do not commit generated files or build output.

## Review

- Open a pull request. CI must pass on the same commit before review is complete.
- Changes that alter the release process, deployment or security controls need the project owner's review before merge.

## Reporting security issues

Do not open a public issue for a vulnerability. Follow [SECURITY](SECURITY.md).
