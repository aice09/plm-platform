# Release process

This page describes what the repository does on a push and on a version tag. Human approval and the GitOps digest update are described in [GitOps](../deployment/gitops.md).

## What runs on each event

| Event | Workflow | Result |
|---|---|---|
| Pull request | `ci.yml` | All CI jobs (see [Testing](testing.md)) |
| Push to `main` | `ci.yml`, then `release.yml` | CI, then images and chart are built and pushed (not tagged as a version) |
| Tag `v*` | `ci.yml`, then `release.yml` | CI, then images and chart are built and pushed with the version tag |

`release.yml` calls `ci.yml` with `workflow_call`. A release proceeds only when the full CI passes on the same commit. The CI `web` job needs `apps/web/package.json` and `apps/web/pnpm-lock.yaml`. Both are committed; the job has not been run in this documentation pass. The concurrency group `release-<ref>` prevents two releases of the same ref from running at once.

## Artifacts

| Artifact | Registry path (from the workflow environment) | Tags |
|---|---|---|
| API image | `IMAGE_API` in `release.yml` (`ghcr.io/<owner>/plm-api`) | Commit SHA (full length); version on tags |
| Web image | `IMAGE_WEB` in `release.yml` (`ghcr.io/<owner>/plm-web`) | Commit SHA; version on tags. |
| Helm chart | `CHART_REPO` in `release.yml` (`oci://ghcr.io/<owner>/charts`), chart name `plm` | Chart version |

Rules enforced by the workflow:

- `latest` is never pushed (`flavor: latest=false`).
- The API image is built with `VERSION` set to the tag name on tags and to the commit SHA otherwise, and `COMMIT` set to the commit SHA. Build arguments for the web image are not described here.
- Images are signed by digest with cosign, keyless.
- Build provenance and an SBOM are attached to the image build.
- The chart is packaged, linted with `--strict`, pushed and signed by digest.

## Chart version rules

- On a tag `vX.Y.Z`, the tag must equal `version` and `appVersion` in `deploy/helm/plm/Chart.yaml`. Otherwise the job fails.
- On `main`, the chart version is `<version>-main.<first 12 characters of the commit>`.

Current values in `Chart.yaml` are `version: 0.11.0` and `appVersion: "0.11.0"`.

## Release summary

The release job writes a summary to the workflow run containing the commit, the chart reference with its digest, and the image references with digests. Copy those digests into the infrastructure repository; see [GitOps](../deployment/gitops.md). The chart itself does not bake in image digests.

## Checklist for a version release

1. Confirm that `CHANGELOG` or release notes exist for the version (the repository does not contain a changelog file yet; see BACKLOG).
2. Confirm that the documentation matches the code for the change set: configuration, endpoints, metrics, alerts and migrations.
3. Confirm that the new migrations are forward-only and that the rollback notes in [Rollback](../deployment/rollback.md) still hold.
4. Update `version` and `appVersion` in `Chart.yaml` to the same value and tag the commit as `v<version>`.
5. Wait for the release workflow to finish. Record the digests from the release summary.
6. Hand the digests to the GitOps step. Do not deploy from `latest`.
7. Verify the deployment as described in [Kubernetes](../deployment/kubernetes.md).

## Not implemented yet

!!! warning "Not implemented yet"
    Automated changelog generation, release notes, automated promotion between environments, the production approval gate in the workflow, and smoke tests after deployment are not implemented in the repository. see BACKLOG
