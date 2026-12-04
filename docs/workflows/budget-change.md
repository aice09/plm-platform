# Budget change

!!! warning "Not implemented yet"
    Budgets, cost allocations, commitments, actuals, forecasts and budget change requests are specified in section 9 of the specification. The repository does not implement them. see BACKLOG

## What exists today

- The project creation request accepts `original_budget_minor` (an integer in minor units, for example cents) and `budget_currency` (an ISO 4217 three-letter code). Both are stored in the provenance record and are not changed afterwards.
- Validation: the amount must be zero or positive, and the currency must match `^[A-Z]{3}$`.
- There is no endpoint for budgets, revisions, cost allocations or budget change requests. `GET /v1/projects/{ref}/budgets` and `POST /v1/projects/{ref}/budget-change-requests` from the specification do not exist.

## Rules the implementation must follow when built

The specification (section 9) sets these rules:

- Budget is a financial limit. Quota is a capacity limit. They are tracked separately, and RMS owns quotas.
- A budget change is a formal change request with impact assessment and approval.
- Old budget values are never overwritten. Prior approved versions are retained.
- Cost allocations are effective-dated and keep their historical attribution after ownership changes (acceptance scenario 11).

## Related

- [Approvals](approvals.md)
- [Project transfer](project-transfer.md)
