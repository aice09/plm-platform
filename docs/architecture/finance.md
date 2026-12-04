# Finance: budgets and cost allocations

Bounded context `internal/finance` (spec sections 8 and 9, backlog FIN-1 and FIN-2). The assumptions
behind these rules are recorded in [ADR-0014](../DECISIONS.md#adr-0014-finance-budgets-and-cost-allocations).

## Budgets (FIN-1)

- Each project has at most one budget. Its versions are numbered from 1. Version 1 is the original
  approved budget (`kind: ORIGINAL`); later versions are revisions (`kind: REVISED`).
- Amounts are integer minor units (`amount_minor`) with an ISO 4217 code (`currency`). No floats.
  The currency is fixed for the life of the budget. There is no exchange rate handling.
- A change is requested with `POST /v1/projects/{ref}/budget-change-requests`. It needs
  `finance.request` (owner and manager), a reason, an impact assessment and the `base_version` the
  requester saw (0 when there is no budget yet). It answers `202` with a `finance.budget_change`
  approval, which is governed like every other approval (separation of duties, one decision step).
- The impact assessment is free text written by the requester. The approval payload also records the
  previous amount and the delta, computed when the request is made.
- On approval the new version is added in the decision's transaction, with its journal events and
  outbox messages (`plm.project.budget_changed.v1`). If the change can no longer be applied (the
  budget moved on, the project is frozen or closed), nothing is written and the approval stays
  pending.
- On rejection nothing is written.
- Old versions are never rewritten: a database trigger refuses updates and deletes.
- `GET /v1/projects/{ref}/budgets?at=` returns the versions in effect at an instant.

Budget is a financial limit. It is not a capacity quota: RMS owns quotas and allocations, and the
finance API has no quota fields. Actual spend, commitments and forecasts are not stored yet (FIN-3).

## Cost allocations (FIN-2)

- A cost allocation plan splits the project's cost across cost centers, departments and
  organizations. Shares are basis points (1 to 10000, where 10000 is 100%). A plan's lines must total
  exactly 10000. The database checks the total when the transaction commits. A plan has 1 to 50 lines (a
  conservative cap, ADR-0014), also checked at commit.
- Plans are requested with `POST /v1/projects/{ref}/cost-allocation-requests` (`202`, governed by a
  `finance.cost_allocation` approval). A new plan replaces the whole previous plan from the moment it
  is approved. It is never backdated.
- A plan is effective from its approval until a later plan closes it. The database allows only one
  effective plan per project at any instant.
- Each line keeps the cost center, the department and the organization that were current when it was
  approved. Those values are never recomputed from `projects.primary_department_id`, so history stays
  attributed after a primary department transfer.
- `GET /v1/projects/{ref}/cost-allocations?at=` returns the lines in effect at an instant, with their
  validity dates.
- A cost center is an opaque reference of up to 64 characters. It is not checked against a source
  system, because none exists yet.

## Checks

- Unit tests (`services/api/internal/finance/domain`) cover the money and plan rules.
- Integration tests (`services/api/tests/finance_test.go`) cover approval applied atomically, a
  rejection that leaves nothing behind, a failed execution that stays pending, allocation history
  after a primary department transfer, the API rules, and the database rules.

## Not yet

- Actuals, commitments, forecasts and remaining budget (FIN-3). No port or adapter exists yet.
- Allocations by amount (only percentages are supported).
- Approval matrices and finance roles (GOV-2).
- Checking currency codes against the ISO list, or the minor-unit exponent of each currency.
