# Lineage: split, merge and spin-off

Lineage records where a project came from and where it went (spec section 12). It is implemented in `services/api/internal/project` (rules in `application/lineage.go`, the link type in `domain/lineage.go`, storage in migration `0010_lineage.sql`). The decision record is [ADR-0019](../DECISIONS.md#adr-0019-project-lineage-governed-split-merge-and-spin-off).

## The three changes

Each change is a governed change request. Nothing is written until an approver decides it, and the decision applies the change in the same transaction.

| Change | Request on (`{ref}`) | Payload | Source outcome | Link |
|---|---|---|---|---|
| Split | the source | `child_ids`: two or more new projects | source becomes `SPLIT` | each child `SPLIT_FROM` the source |
| Merge | the survivor | `predecessor_ids`: two or more projects | each predecessor becomes `MERGED` | each predecessor `MERGED_INTO` the survivor |
| Spin-off | the parent | `child_ids`: exactly one new project | parent stays live | the child `SPUN_OFF_FROM` the parent |

```text
POST /v1/projects/{ref}/change-requests
{"kind": "project.split", "payload": {"child_ids": ["<id>", "<id>"]}, "reason": "..."}
```

Then an approver decides the approval with `POST /v1/approvals/{id}/decision`. The `project.split`, `project.merge` and `project.spin_off` kinds take the policy in `GET /v1/admin/approval-policies` like every other kind.

## Rules

- Every source, survivor and predecessor is `ACTIVE`, `ON_HOLD` or `SUSPENDED`.
- A child is a new `DRAFT` project with no lineage. Normal initiation creates it, so its provenance is its own.
- A merge may not make a project its own ancestor.
- A change names at most 20 projects, with no duplicates, and never the anchor project itself.
- The requester needs `governance.request` and read access on every involved project. Unreadable projects return `404`.
- The decider needs the step's role and may not be the requester, nor the initiator of any involved project.
- While a lineage change is pending, no involved project can take another change request, and no lineage change can start on it. The conflict returns `409`. Concurrent requests are serialized by advisory locks on the involved projects, so exactly one of two overlapping requests opens.
- A split source or merge predecessor with blocking closure facts cannot be ended. Blocking facts are external grants not yet ended, open or allocated RMS resources, and other pending approvals. The request returns `409`, and so does a decision made while the facts stand. A spin-off leaves its parent live and is not refused for them.
- The rules are checked at the request (nothing is written but the approval) and again at the decision. A decision refused at execution leaves the approval `PENDING`.
- The requester can withdraw a pending lineage request with `POST /v1/approvals/{id}/cancel`. That frees the involved projects for other changes.
- A lineage approval is visible only to a reader of every involved project. A `409` for another change names neither the approval nor a hidden project.

## What does not move

The spec does not say which members, budgets, resources, grants or obligations move in a split or merge. Lineage records only the links, so nothing moves. The full closure checklist (spec 13.1) does not run for these changes; only the blocking closure facts above refuse them. These questions are open: BACKLOG LIN-2 (what moves), LIN-3 (full checklist), LIN-4 (spin-off parent state and child states), and LIN-5 (whether a split creates its children).

## Reading the graph

`GET /v1/projects/{ref}/lineage?depth=3` returns the ancestors and descendants of a project. `depth` defaults to 3 and may be at most 10. Each direction is walked breadth-first, and a visited set stops a cycle from looping. Projects the caller cannot read are left out, with their links, so the graph reveals nothing about them.

The response has `nodes` (each with `direction` `root`, `ancestor` or `descendant`, and its `depth`) and `links` (each with its relation, ancestor, descendant, approval and time).

## The journal

Links are append-only: the database refuses to update, delete or truncate `project_lineage`. Each involved project journals a `lineage_recorded` event that lists the links touching it. A source that is split or merged also journals its `status_changed` event.
