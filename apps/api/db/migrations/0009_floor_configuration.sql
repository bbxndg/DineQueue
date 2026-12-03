-- F-19 / S3-AC-09 Host floor setup and web seating activation. Additive only:
-- no configuration grant is assigned, and floor inventory stays in 0004 tables.

-- Explicit per-restaurant configuration permission. Ordinary queue grants
-- (operator_queue_permissions) never imply it. Only the operator CLI writes rows.
CREATE TABLE restaurant_configuration_grants (
 restaurant_id uuid NOT NULL REFERENCES restaurants(id) ON DELETE RESTRICT,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 is_active boolean NOT NULL DEFAULT true,
 granted_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 revoked_at timestamptz,
 PRIMARY KEY (restaurant_id,user_id),
 CHECK ((is_active AND revoked_at IS NULL) OR (NOT is_active AND revoked_at IS NOT NULL)),
 CHECK (updated_at >= granted_at)
);
CREATE INDEX restaurant_configuration_grants_user ON restaurant_configuration_grants(user_id) WHERE is_active;

-- Append-only record of accepted configuration actions. No passwords, tokens,
-- customer data or free text: only actor, action, version and change counts.
CREATE TABLE floor_configuration_audit (
 id uuid PRIMARY KEY,
 restaurant_id uuid NOT NULL REFERENCES restaurants(id) ON DELETE RESTRICT,
 actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 action text NOT NULL CHECK (action IN ('UPDATE_LAYOUT','ENABLE_SEATING')),
 layout_version bigint NOT NULL CHECK (layout_version > 0),
 queue_id uuid REFERENCES service_queues(id) ON DELETE RESTRICT,
 changes jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(changes) = 'object'),
 occurred_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 CHECK ((action = 'ENABLE_SEATING') = (queue_id IS NOT NULL))
);
CREATE INDEX floor_configuration_audit_time ON floor_configuration_audit(restaurant_id,occurred_at,id);
CREATE FUNCTION floor_configuration_audit_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'floor_configuration_audit is append-only';
END $$;
CREATE TRIGGER floor_configuration_audit_no_update BEFORE UPDATE ON floor_configuration_audit
 FOR EACH ROW EXECUTE FUNCTION floor_configuration_audit_immutable();

-- A single atomic edit may swap names/codes; uniqueness is checked at commit.
ALTER TABLE floor_zones
 DROP CONSTRAINT floor_zones_restaurant_id_name_key,
 ADD CONSTRAINT floor_zones_restaurant_id_name_key UNIQUE (restaurant_id,name) DEFERRABLE INITIALLY IMMEDIATE;
ALTER TABLE dining_tables
 DROP CONSTRAINT dining_tables_restaurant_id_code_key,
 ADD CONSTRAINT dining_tables_restaurant_id_code_key UNIQUE (restaurant_id,code) DEFERRABLE INITIALLY IMMEDIATE;

-- Preserve the table label each historical group member had before renames are
-- possible. Existing rows take the current (never yet renamable) code; new rows
-- are filled from the table at insert time by every insert path.
ALTER TABLE seating_assignment_tables ADD COLUMN table_code_snapshot varchar(20);
UPDATE seating_assignment_tables m SET table_code_snapshot = t.code
 FROM dining_tables t WHERE t.id = m.table_id;
ALTER TABLE seating_assignment_tables
 ALTER COLUMN table_code_snapshot SET NOT NULL,
 ADD CHECK (length(trim(table_code_snapshot)) > 0);
CREATE FUNCTION seating_member_code_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.table_code_snapshot IS NULL THEN
  SELECT code INTO NEW.table_code_snapshot FROM dining_tables WHERE id = NEW.table_id;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER seating_member_code_snapshot BEFORE INSERT ON seating_assignment_tables
 FOR EACH ROW EXECUTE FUNCTION seating_member_code_snapshot();
CREATE FUNCTION seating_member_code_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.table_code_snapshot IS DISTINCT FROM OLD.table_code_snapshot THEN
  RAISE EXCEPTION 'historical table label is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER seating_member_code_immutable BEFORE UPDATE ON seating_assignment_tables
 FOR EACH ROW EXECUTE FUNCTION seating_member_code_immutable();
