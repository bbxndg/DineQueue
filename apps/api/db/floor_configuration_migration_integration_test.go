//go:build integration

package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"dinequeue.local/api/internal/platform/postgres"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// F07 (S3-AC-09): upgrading a populated S1/S2 database to 0009 keeps tickets,
// assignments and member history unchanged, labels existing members with their
// table code, grants nothing and is safe to rerun.
func TestFloorConfigurationMigrationPreservesSeatingHistory(t *testing.T) {
	ctx := context.Background()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Fatal("isolated TEST_DATABASE_URL required")
	}
	root, err := postgres.Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	rootPool, _ := root.DB()
	defer rootPool.Close()
	name := "floor_config_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := root.Exec("CREATE SCHEMA " + name).Error; err != nil {
		t.Fatal(err)
	}
	defer root.Exec("DROP SCHEMA " + name + " CASCADE")
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", name)
	parsed.RawQuery = query.Encode()
	database, err := postgres.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := database.DB()
	defer pool.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := database.Exec(sql, args...).Error; err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	exec("CREATE TABLE schema_migrations(version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())")
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() >= "0009" {
			break
		}
		contents, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		exec(string(contents))
		exec("INSERT INTO schema_migrations(version,checksum) VALUES (?,?)", file.Name(), fmt.Sprintf("%x", sha256.Sum256(contents)))
	}
	restaurant, queue, host, customer := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	zone, t4, t5, entry, assignment := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO restaurants(id,name) VALUES (?,'Populated')", restaurant)
	exec("INSERT INTO restaurant_floor_state(restaurant_id,layout_version) VALUES (?,3)", restaurant)
	exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix,operations_mode) VALUES (?,?,'Seated','S','SEATING')", queue, restaurant)
	exec("INSERT INTO users(id,display_name,email,password_hash,role) VALUES (?,'Host','pop-host@example.test','unchanged','HOST'),(?,'Guest','pop-guest@example.test','unchanged','CUSTOMER')", host, customer)
	exec("INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES (?,?)", host, queue)
	exec("INSERT INTO floor_zones(id,restaurant_id,name) VALUES (?,?,'Terrace')", zone, restaurant)
	exec("INSERT INTO dining_tables(id,restaurant_id,zone_id,code,capacity,status,position_x,position_y) VALUES (?,?,?,'T4',6,'OCCUPIED',20,50),(?,?,?,'T5',4,'OCCUPIED',50,50)", t4, restaurant, zone, t5, restaurant, zone)
	low, high := t4, t5
	if low > high {
		low, high = high, low
	}
	exec("INSERT INTO table_connections(restaurant_id,zone_id,table_low_id,table_high_id) VALUES (?,?,?,?)", restaurant, zone, low, high)
	exec(`INSERT INTO queue_entries(id,queue_id,customer_id,service_date,sequence_number,party_size,status,joined_at,called_at,called_by,completed_at,completed_by,is_ready)
 VALUES (?,?,?,'2026-11-20',1,10,'COMPLETED','2026-11-20T10:00:00Z','2026-11-20T10:05:00Z',?,'2026-11-20T10:06:00Z',?,true)`, entry, queue, customer, host, host)
	exec(`INSERT INTO seating_assignments(id,queue_id,entry_id,restaurant_id,zone_id,status,capacity_snapshot,held_at,hold_expires_at,seated_at)
 VALUES (?,?,?,?,?,'ACTIVE',10,'2026-11-20T10:05:00Z','2026-11-20T10:10:00Z','2026-11-20T10:06:00Z')`, assignment, queue, entry, restaurant, zone)
	exec("INSERT INTO seating_assignment_tables(assignment_id,table_id,restaurant_id,zone_id,capacity_snapshot) VALUES (?,?,?,?,6),(?,?,?,?,4)", assignment, t4, restaurant, zone, assignment, t5, restaurant, zone)
	exec(`INSERT INTO operation_events(id,queue_id,entry_id,assignment_id,actor_id,action,from_state,to_state,occurred_at)
 VALUES (?,?,?,?,?,'SEAT','HELD','ACTIVE','2026-11-20T10:06:00Z')`, uuid.NewString(), queue, entry, assignment, host)

	snapshot := func(db *gorm.DB) map[string]string {
		out := map[string]string{}
		for _, table := range []string{"users", "queue_entries", "seating_assignments", "operation_events", "table_connections", "operator_queue_permissions", "restaurant_floor_state", "service_queues", "floor_zones"} {
			var data string
			if err := db.Raw("SELECT COALESCE(jsonb_agg(to_jsonb(t) - 'archived' - 'cancel_reason' ORDER BY (to_jsonb(t) - 'archived' - 'cancel_reason')::text),'[]')::text FROM " + table + " t").Scan(&data).Error; err != nil {
				t.Fatal(err)
			}
			out[table] = data
		}
		var members, tables string
		db.Raw("SELECT jsonb_agg(to_jsonb(t) - 'table_code_snapshot' ORDER BY t.table_id)::text FROM seating_assignment_tables t").Scan(&members)
		db.Raw("SELECT jsonb_agg(to_jsonb(t) - 'archived' - 'cancel_reason' - 'configured_in_service' ORDER BY t.id)::text FROM dining_tables t").Scan(&tables)
		out["members"], out["tables"] = members, tables
		return out
	}
	before := snapshot(database)
	if err := Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	after := snapshot(database)
	var invalidCancelReason int64
	if err := database.Raw("SELECT count(*) FROM queue_entries WHERE cancel_reason IS NOT NULL").Scan(&invalidCancelReason).Error; err != nil || invalidCancelReason != 0 {
		t.Fatalf("migration changed legacy cancellation reason %d %v", invalidCancelReason, err)
	}

	var badArchive int64
	if err := database.Raw("SELECT count(*) FROM dining_tables WHERE archived OR configured_in_service IS NOT NULL").Scan(&badArchive).Error; err != nil || badArchive != 0 {
		t.Fatalf("migration changed initial preferences %d %v", badArchive, err)
	}

	for table, want := range before {
		if after[table] != want {
			t.Fatalf("0009 changed %s:\n%s\n%s", table, want, after[table])
		}
	}
	var labels []string
	database.Raw("SELECT table_code_snapshot FROM seating_assignment_tables ORDER BY table_code_snapshot").Scan(&labels)
	if strings.Join(labels, ",") != "T4,T5" {
		t.Fatalf("member labels %v", labels)
	}
	for _, table := range []string{"restaurant_configuration_grants", "floor_configuration_audit"} {
		var n int64
		database.Table(table).Count(&n)
		if n != 0 {
			t.Fatalf("%s rows %d", table, n)
		}
	}
	// Historical labels are fixed: a later rename cannot rewrite them.
	if err := database.Exec("UPDATE seating_assignment_tables SET table_code_snapshot='X' WHERE assignment_id=?", assignment).Error; err == nil {
		t.Fatal("historical member label was mutable")
	}
	if err := database.Exec("UPDATE floor_configuration_audit SET action='ENABLE_SEATING'").Error; err != nil {
		t.Fatal(err) // zero rows: trigger fires per row only
	}
}
