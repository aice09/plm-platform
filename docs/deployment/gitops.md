# GitOps

The release workflow publishes images and the chart, and records their digests in the run summary. Deployment is performed by a GitOps controller that reconciles an environment's values. This repository does not contain the controller configuration or any cluster credentials.

## Flow

```mermaid
flowchart LR
    ci["CI (ci.yml)"] --> rel["Release (release.yml)"]
    rel --> ghcr[("Registry: images and chart, signed by digest")]
    rel --> sum["Run summary: digests and chart version"]
    sum --> infra["Infrastructure repository (values with digests)"]
    infra --> argo["Argo CD (manual sync)"]
    argo --> cluster["Namespace with PLM release"]
```

1. CI must pass on the commit.
2. Release builds and pushes the API image, the web image and the chart. Each is tagged with the commit SHA; releases on version tags also get the version tag. `latest` is never pushed.
3. The release summary lists the digests. A person or the coordinator copies them into the environment values in the infrastructure repository: `api.image.digest`, `worker.image.digest`, `web.image.digest`, and the chart version.
4. Argo CD syncs the release. Sync is manual, as the chart README states.
5. The migration Job runs as a `PreSync` hook before the Deployments change.
6. Record, for each deployment: the Git commit, the three image digests, the chart version and the sync result.

## Rules

- Deploy by digest. Tags are for humans; digests are the source of truth.
- Do not store cluster-admin kubeconfigs in this repository or in repository secrets.
- Do not make ad-hoc `kubectl` changes to PLM resources. Changes go through the values in the infrastructure repository, so the next sync does not revert them.
- Do not sync a chart version that renders a migration your database cannot run; check the migration list in `services/api/migrations` against the database first.

## What this repository does not contain

- The Argo CD `Application` definition, the environment values files and the infrastructure repository layout. Those live outside this repository.
- Automated digest promotion. The current process is manual.
- Environment promotion between staging and production. The chart comments refer to environment values files, but the repository does not include them. see BACKLOG

## Related

- [Release process](../development/release-process.md)
- [Helm chart](helm.md)
- [Rollback](rollback.md)
