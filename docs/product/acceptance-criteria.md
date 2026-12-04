# Acceptance criteria

This page tracks the 23 essential acceptance scenarios from specification section 22.2 against the repository.

Status values:

- **Implemented and tested**: the behaviour exists and a test function in the repository asserts it.
- **Partially**: some of the behaviour exists or is tested, and the rest is missing or untested.
- **Not yet**: no implementation, or only schema without behaviour.

The status describes what the repository contains. It does not record whether a particular CI run passed. Check the CI results for the commit you are assessing. The integration tests in `services/api/tests` run only when `PLM_TEST_DATABASE_URL` is set, so a local run without that variable skips them.

Test names refer to `services/api/tests/integration_test.go` (integration) and `services/api/internal/**/..._test.go` (domain unit tests).

| # | Scenario | Status | Evidence in repository |
|---|---|---|---|
| 1 | Create a project and preserve initiator, original owner, sponsor and initial department | Implemented and tested | `TestProjectLifecycleThroughGovernance`, `TestInitiateCapturesProvenance` |
| 2 | Submit, review, approve and activate a project | Partially | `TestProjectLifecycleThroughGovernance` covers submit, approval and activation. The explicit `start_review` and `return` actions are not tested. |
| 3 | Add multiple participating departments while maintaining one primary department | Implemented and tested | `TestDepartmentParticipation`, `TestDepartmentParticipationAccessAndFreeze` (`services/api/tests/participation_test.go`). Cross-organization joins need an approval. |
| 4 | Add a user to multiple projects without changing their Talaan department | Implemented and tested | `TestMembershipAndIsolation` |
| 5 | Department membership alone does not grant project access | Implemented and tested | `TestMembershipAndIsolation` (the department user gets `404` and an empty list) |
| 6 | Change a project manager while preserving the original manager history | Implemented and tested | `TestProjectLifecycleThroughGovernance` (handover), `TestInitiateCapturesProvenance` |
| 7 | Transfer project ownership through the complete approval workflow | Not yet | The domain method `TransferOwnership` exists and is unit-tested (`TestOwnershipAndDepartment`), but no workflow or endpoint calls it. see BACKLOG |
| 8 | Reject a transfer and verify no ownership mutation occurred | Not yet | No transfer requests. see BACKLOG |
| 9 | Fail a downstream RMS operation and verify durable recovery | Not yet | No RMS integration. see BACKLOG |
| 10 | Transfer some resources, retain others, decommission only approved resources | Not yet | No resource model. see BACKLOG |
| 11 | Preserve historical cost allocations after transfer | Not yet | No cost allocations. see BACKLOG |
| 12 | Handle initiator departure without losing provenance | Partially | Provenance is immutable and asserted (`TestProjectLifecycleThroughGovernance`). No test covers a deactivated initiator. |
| 13 | Handle department dissolution and identify affected projects | Partially | `TestDepartmentDissolution` covers drift detection, idempotent recording and no ownership rewrite. No endpoint lists affected projects, and the moved-department case is not tested. |
| 14 | Expire an external collaborator and trigger required downstream revocation | Partially | `TestMembershipAndIsolation` covers expiry and the `plm.project.member_expired.v1` outbox row. Revocation in Data Sharing or RMS is outside this repository. Since SHR-1, an external grant that ends (expiry, removal or revalidation) owes Data Sharing a notice through the port; `TestNoticeIsSentOnceAndCleared` and `TestExpiryRevalidatesOtherExternalGrants` cover it. The Data Sharing adapter is still missing. |
| 15 | Suspend and reopen a project through approval | Partially | Domain test `TestHappyLifecycle` covers the transitions. No API-level test covers suspend, reinstate or reopen approvals. |
| 16 | Close a project without deleting its data or history | Implemented and tested | `TestProjectLifecycleThroughGovernance` (governed close, read-only afterwards, `DELETE` refused) |
| 17 | Split a project and preserve lineage | Implemented and tested | `tests/lineage_test.go` (`TestLineageSplitMarksSourceAndLinksChildren`): the source becomes SPLIT only after approval, each child is linked and journaled. Children must already exist as new DRAFT projects. see BACKLOG LIN-5 |
| 18 | Merge projects and preserve predecessor histories | Implemented and tested | `tests/lineage_test.go` (`TestLineageMergeMarksPredecessorsAndKeepsSurvivor`): predecessors become MERGED with links to the survivor, and every history keeps its journal. Members and budgets are not moved. see BACKLOG LIN-2 |
| 19 | Query the project state and membership at a historical timestamp | Implemented and tested | `TestProjectLifecycleThroughGovernance` (`history/at`), `TestMembershipAndIsolation` (members at an instant) |
| 20 | Verify corrections are represented as correction or reversal events | Not yet | The journal is append-only and tested (`TestProjectLifecycleThroughGovernance`). The `correction_of` column exists, but no code creates correction events. see BACKLOG |
| 21 | Verify duplicate API requests and duplicate events do not create duplicate actions | Partially | `TestIdempotencyAndTokens` covers replay of a repeated POST and refusal of a reused key with a different body. Duplicate delivery of events is handled by consumers, which are outside this repository. |
| 22 | Verify JWT audience, issuer, signature and expiry failures are rejected | Implemented and tested | `TestIdempotencyAndTokens` (no token, malformed token, wrong audience, wrong issuer, expired, forged signature) |
| 23 | Verify one project cannot access another project's members, budgets, resources or audit data without authorization | Partially | `TestMembershipAndIsolation` and `TestProjectLifecycleThroughGovernance` cover members, history and project reads. Budgets and resources have no endpoints. |

## Summary

| Status | Count |
|---|---|
| Implemented and tested | 8 |
| Partially | 7 |
| Not yet | 8 |

Counts are taken from the table above.
