-- Cross-organization participation requests are independent per department, so
-- several may be pending on one project (like membership.external_access).
-- Forward-only: recreates the partial unique index of 0001 with one more exemption.
DROP INDEX approvals_one_pending;
CREATE UNIQUE INDEX approvals_one_pending ON approvals (project_id, kind)
    WHERE status = 'PENDING' AND kind NOT IN ('membership.external_access', 'participation.cross_org');
