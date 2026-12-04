-- LIN-1: project lineage (spec section 12). A link records that one project came from or
-- merged into another. ancestor_id is the source, predecessor or parent; descendant_id is the
-- child or survivor. Links are append-only: an approved split, merge or spin-off is a fact.
-- Forward-only. Applied once: schema_migrations records it.

CREATE TABLE project_lineage (
    id             uuid PRIMARY KEY,
    relation       text NOT NULL CHECK (relation IN ('SPLIT_FROM', 'MERGED_INTO', 'SPUN_OFF_FROM')),
    ancestor_id    uuid NOT NULL REFERENCES projects (id),
    descendant_id  uuid NOT NULL REFERENCES projects (id),
    approval_id    uuid NOT NULL REFERENCES approvals (id),
    recorded_at    timestamptz NOT NULL,
    CHECK (ancestor_id <> descendant_id),
    UNIQUE (relation, ancestor_id, descendant_id)
);
CREATE INDEX project_lineage_ancestor_idx ON project_lineage (ancestor_id);
CREATE INDEX project_lineage_descendant_idx ON project_lineage (descendant_id);

CREATE TRIGGER project_lineage_append_only BEFORE UPDATE OR DELETE ON project_lineage FOR EACH ROW EXECUTE FUNCTION plm_append_only();
CREATE TRIGGER project_lineage_no_truncate BEFORE TRUNCATE ON project_lineage FOR EACH STATEMENT EXECUTE FUNCTION plm_append_only();
