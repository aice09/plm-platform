-- FIN-4: a budget version's currency must equal its budget's currency. The domain
-- already enforces this; the composite foreign key is the database backstop.
-- Forward-only. Existing rows satisfy it because the domain wrote them, so the
-- constraint validates on apply. Applied once: schema_migrations records it.

ALTER TABLE project_budgets
    ADD CONSTRAINT project_budgets_id_currency_key UNIQUE (id, currency);

ALTER TABLE project_budget_versions
    ADD CONSTRAINT project_budget_versions_budget_currency_fkey
    FOREIGN KEY (budget_id, currency) REFERENCES project_budgets (id, currency);
