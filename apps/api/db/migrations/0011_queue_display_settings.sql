-- S3 Feat 6 / F-12 public now-serving display. Explicit per-queue settings with a
-- globally unique reviewed slug, separate from queue activity. No row means the
-- display is disabled (default off); this migration creates no rows. The slug only
-- names a public URL; it is never an authorization mechanism.
CREATE TABLE queue_display_settings (
 queue_id uuid PRIMARY KEY REFERENCES service_queues(id),
 slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{2,63}$'),
 enabled boolean NOT NULL DEFAULT false,
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 updated_by uuid NOT NULL REFERENCES users(id),
 updated_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
