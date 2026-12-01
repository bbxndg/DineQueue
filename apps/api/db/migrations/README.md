# SQL migrations

`0001_auth.sql` creates F-01 users, hashed sessions, restaurant/service queue and
operator grants. `0002_queue_entries.sql` (F-02) adds daily ticket counters, queue
entries and their CHECK/partial unique indexes. `0003_customer_readiness.sql` adds Lab 7 readiness. `0004_floor_inventory.sql` adds the floor and MANUAL policy defaults. `0005_seating_lifecycle.sql` adds group assignments/memberships, action records/events and additive terminal lifecycle fields. Existing queues remain MANUAL. `0006_cancel_event_without_assignment.sql` (#53) lets a customer-cancel audit event omit the assignment. `0007_customer_history_index.sql` (S3 #56) adds a partial index for owner-scoped terminal history keyset reads; no data change. `0008_operations_reporting.sql` (S3 Feat 4) adds forward-effective inventory snapshots and reporting indexes. `0009_floor_configuration.sql` (S3 Feat 5, F-19) adds operator-provisioned restaurant configuration grants (none assigned), an append-only configuration audit, deferrable zone-name/table-code uniqueness for atomic edits, and an immutable historical table label on group members (backfilled from current codes). `0010_seating_member_table_index.sql` (Feat 5 review) indexes membership history by table for the floor-setup busy/history check; no data change. `0011_queue_display_settings.sql` (S3 Feat 6) adds per-queue public display settings (unique slug, enabled flag, version); it creates no rows, so every display starts disabled. `0012_queue_display_audit.sql` (Feat 6 review) adds the append-only history of display setting changes.

Operator-only F-19 grants: `go run -buildvcs=false ./cmd/db grant-floor-configuration --restaurant-id=<uuid> --host-id=<uuid> --confirm-database=<current database>` (and `revoke-floor-configuration`); add `--i-understand-production` when `APP_ENV=production`. Hosts cannot grant themselves; a queue grant alone never allows floor setup.

Add reviewed, versioned PostgreSQL SQL migrations when extending the S1 domain
schema. GORM persistence models must follow that schema; application startup must not
call AutoMigrate. Keep foreign keys, CHECK constraints, partial unique indexes and
data-preserving schema changes explicit.

From `apps/api`, `go run -buildvcs=false ./cmd/db migrate` applies embedded migrations
under an advisory lock and one transaction. Applied checksums are immutable; add a
new migration rather than editing an applied file. `go run -buildvcs=false ./cmd/db seed`
creates demo accounts from environment (disabled in production). Neither runs on
API startup. Existing accounts/passwords and revoked grants are preserved by seed.
Do not run seed against a live customer database. Back up before schema changes;
no destructive down command is provided.
