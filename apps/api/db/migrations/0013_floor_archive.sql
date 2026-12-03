-- Keep identities/history while separating retirement from temporary availability.
ALTER TABLE floor_zones ADD COLUMN archived boolean NOT NULL DEFAULT false;
ALTER TABLE dining_tables ADD COLUMN archived boolean NOT NULL DEFAULT false,
 ADD COLUMN configured_in_service boolean;
-- NULL preserves existing tools/fixtures: until configured, service follows status.
ALTER TABLE dining_tables ADD CONSTRAINT archived_table_idle CHECK (NOT archived OR status='OUT_OF_SERVICE');
