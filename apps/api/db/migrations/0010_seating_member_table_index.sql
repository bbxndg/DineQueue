-- S3 Feat 5 review (PR #72): the floor-setup busy/history check runs
-- EXISTS(seating_assignment_tables WHERE table_id = ...) for every table while
-- holding the restaurant floor lock. The PK leads with assignment_id and the only
-- table_id index is the partial live-claim index, so history probes scanned all
-- members (populated plan: 1,404 buffers / ~7 ms per table without history,
-- 2 buffers / 0.06 ms with this index). Additive; no data changes.
CREATE INDEX idx_seating_assignment_tables_table ON seating_assignment_tables (table_id);
