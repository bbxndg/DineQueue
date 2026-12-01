-- S3 Feat 6 review (PR #78): append-only history of public display setting
-- changes. Enabling a public page is privacy-relevant, so every accepted change
-- records who changed what and when, in the same transaction as the change.
-- No customer data or free text: only actor, version and before/after state.
CREATE TABLE queue_display_audit (
 id uuid PRIMARY KEY,
 queue_id uuid NOT NULL REFERENCES service_queues(id) ON DELETE RESTRICT,
 actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 version bigint NOT NULL CHECK (version > 0),
 enabled_before boolean,
 slug_before text,
 enabled_after boolean NOT NULL,
 slug_after text NOT NULL,
 occurred_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 CHECK ((enabled_before IS NULL) = (slug_before IS NULL)),
 UNIQUE (queue_id, version)
);
CREATE FUNCTION queue_display_audit_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'queue_display_audit is append-only';
END $$;
CREATE TRIGGER queue_display_audit_no_update BEFORE UPDATE ON queue_display_audit
 FOR EACH ROW EXECUTE FUNCTION queue_display_audit_immutable();
