-- SEC-6 (threat model F-2): canonical journal hash. Version 1 joined fields with an
-- unescaped '|' through concat_ws, which skips NULLs, so text could move between
-- fields (reason 'a|b', approval_ref '' hashes like 'a', 'b|') and several columns
-- were not covered at all. Version 2 hashes a jsonb array of every column except
-- the hash itself; JSON escaping and explicit nulls make field boundaries unambiguous.
-- Existing rows keep version 1 and stay verifiable. Forward-only.
-- Adding a column with a constant default does not rewrite the table or fire row triggers.

ALTER TABLE project_events ADD COLUMN hash_version smallint NOT NULL DEFAULT 1
    CONSTRAINT project_events_hash_version_known CHECK (hash_version IN (1, 2));
ALTER TABLE project_events ALTER COLUMN hash_version SET DEFAULT 2;

-- Exactly the 0001 formula, kept for rows written before this migration.
CREATE FUNCTION plm_event_hash_v1(e project_events) RETURNS bytea LANGUAGE sql STABLE AS $$
  SELECT sha256(convert_to(concat_ws('|', encode(e.prev_hash, 'hex'), e.id::text, e.project_id::text,
      e.aggregate_type, e.aggregate_id::text, e.type, e.actor::text,
      to_char(e.occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'), e.reason, e.approval_ref,
      e.payload::text), 'UTF8'))
$$;

-- Timestamps are rendered in UTC so the hash does not depend on the session time zone.
CREATE FUNCTION plm_event_hash_v2(e project_events) RETURNS bytea LANGUAGE sql STABLE AS $$
  SELECT sha256(convert_to(jsonb_build_array(
      2, encode(e.prev_hash, 'hex'), e.seq, e.id, e.project_id, e.aggregate_type, e.aggregate_id, e.type,
      e.schema_version, e.actor,
      to_char(e.occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'),
      to_char(e.effective_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US'),
      e.reason, e.approval_ref, e.correlation_id, e.causation_id, e.correction_of, e.payload, e.snapshot
  )::text, 'UTF8'))
$$;

-- The one hash definition: the trigger and VerifyChain both call this.
CREATE FUNCTION plm_event_hash(e project_events) RETURNS bytea LANGUAGE sql STABLE AS $$
  SELECT CASE e.hash_version WHEN 1 THEN plm_event_hash_v1(e) WHEN 2 THEN plm_event_hash_v2(e) END
$$;

CREATE OR REPLACE FUNCTION plm_event_chain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- serialise appends per project so the chain is linear
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.project_id::text, 0));
  SELECT hash INTO NEW.prev_hash FROM project_events WHERE project_id = NEW.project_id ORDER BY seq DESC LIMIT 1;
  NEW.hash_version := 2; -- writers cannot pick the weaker version
  NEW.hash := plm_event_hash(NEW);
  RETURN NEW;
END $$;
