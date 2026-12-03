-- Forward-effective inventory coverage for operations reports and future floor edits.
CREATE TABLE floor_configuration_snapshots (
 id uuid PRIMARY KEY,
 restaurant_id uuid NOT NULL REFERENCES restaurants(id) ON DELETE RESTRICT,
 effective_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 layout_version bigint NOT NULL CHECK (layout_version > 0),
 tables jsonb NOT NULL CHECK (jsonb_typeof(tables) = 'array')
);
CREATE INDEX floor_configuration_snapshot_time
 ON floor_configuration_snapshots(restaurant_id,effective_at,id);

-- The first complete snapshot describes only the state observed at migration time.
INSERT INTO floor_configuration_snapshots(id,restaurant_id,effective_at,layout_version,tables)
SELECT gen_random_uuid(),r.id,statement_timestamp(),COALESCE(f.layout_version,1),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('tableId',t.id,'zoneId',t.zone_id,
 'code',t.code,'capacity',t.capacity,'inService',z.is_active AND t.status<>'OUT_OF_SERVICE') ORDER BY t.id)
 FROM dining_tables t JOIN floor_zones z ON z.id=t.zone_id AND z.restaurant_id=t.restaurant_id
 WHERE t.restaurant_id=r.id),'[]'::jsonb)
FROM restaurants r LEFT JOIN restaurant_floor_state f ON f.restaurant_id=r.id;

CREATE INDEX operation_events_queue_time ON operation_events(queue_id,occurred_at DESC,id DESC);
CREATE INDEX seating_assignments_report_scope ON seating_assignments(queue_id,zone_id);
