# Contributing

This page describes the development workflow for the PLM repository. The repository-level summary is `CONTRIBUTING.md` at the repository root.

## Before you start

1. Read [Prerequisites](../getting-started/prerequisites.md) and set up [Local development](../getting-started/local-development.md).
2. Read the specification sections relevant to your change. Specification items that are not implemented are listed in [Requirements](../product/requirements.md).
3. Check the backlog. If the change is not on it, raise it with the coordinator first.

## Branches and commits

- Use a feature branch for each non-trivial change.
- Keep commits small and logical. Write messages that say what changed and why.
- Do not commit secrets, environment files, private keys, kubeconfig files or local values overrides. `.gitignore` covers the common cases; check `git status` before committing.
- Do not force-push a shared branch.

## Pull requests

A pull request should contain:

- the purpose and the acceptance criteria it addresses;
- the commands you ran and their results (not a claim that tests passed when they were not run);
- risk notes: data changes, migrations, configuration changes, changes to the chart or to permissions;
- documentation updates for any behaviour, configuration, endpoint or metric that changed.

The repository rules for documentation are in the "Documentation" section of [Coding standards](coding-standards.md).

## Changes that need extra care

| Change | Extra requirement |
|---|---|
| New migration | Add a new file; never edit an applied one. CI applies migrations twice and compares schemas. |
| Configuration variable | Document it in [Configuration](../getting-started/configuration.md) and, if the chart renders it, in [Helm chart](../deployment/helm.md) |
| Endpoint | Update [API overview](../api/overview.md) and the OpenAPI document once it exists |
| Permission or role change | Update [Security](../architecture/security.md) and the seed data in the migration |
| Metric or alert | Update [Monitoring and alerting](../operations/monitoring-and-alerting.md) and the PrometheusRule template |
| Chart change | Run the Helm checks in [Testing](testing.md) for every values file in `deploy/helm/plm/ci/` |

## Review

- Reviewers check the diff, not only the description.
- Changes to authorization, separation of duties, the journal or the outbox need a reviewer who did not write the change.
- A review approval is recorded only when the platform records it. An agent's statement that a change is approved is not an approval.

## Security issues

Do not open a public issue for a security problem. Follow `SECURITY.md` in the repository root.
