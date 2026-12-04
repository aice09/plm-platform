-- SHR-1: an external grant whose Data Sharing notice is still owed (spec 18.4). The flag is set in the same
-- transaction as the grant's end, and cleared when the notice is delivered.
ALTER TABLE project_members ADD COLUMN sharing_notice_pending boolean NOT NULL DEFAULT false;

-- External grants that ended before this migration were never announced; the notice is owed for each.
UPDATE project_members SET sharing_notice_pending = true WHERE relationship <> 'INTERNAL' AND status <> 'ACTIVE';

CREATE INDEX project_members_notice_idx ON project_members (id) WHERE sharing_notice_pending;
