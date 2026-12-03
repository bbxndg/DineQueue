//go:build integration

package queue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"dinequeue.local/api/internal/auth"
	"github.com/google/uuid"
)

// F-19 / S3-AC-09, STS F01–F07, against isolated real PostgreSQL.

const demoRestaurant = "30000000-0000-4000-8000-000000000001"

func currentDatabase(t *testing.T, f fixture) string {
	t.Helper()
	var name string
	if err := f.db.Raw("SELECT current_database()").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	return name
}

func grantConfiguration(t *testing.T, f fixture, restaurantID, hostID string, revoke bool) ConfigurationGrantResult {
	t.Helper()
	out, err := ProvisionConfigurationGrant(context.Background(), f.db, ConfigurationGrantOptions{RestaurantID: restaurantID, HostID: hostID, Database: currentDatabase(t, f), Revoke: revoke})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func configRequest(t *testing.T, f fixture, method, path, token, body string, csrf bool) reply {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Cookie", f.auth.CookieName+"="+token)
	}
	if csrf {
		req.Header.Set("Origin", testOrigin)
		req.Header.Set("X-CSRF-Token", auth.CSRFToken(token))
	}
	return send(t, f, req)
}

func configPath(restaurantID string) string {
	return "/api/v1/host/restaurants/" + restaurantID + "/floor-configuration"
}

// layoutBody converts a committed configuration into an exact PUT body.
func layoutBody(cfg FloorConfiguration, edit func(m map[string]any)) string {
	zones, tables, connections := []any{}, []any{}, []any{}
	for _, z := range cfg.Zones {
		zones = append(zones, map[string]any{"id": z.ID, "name": z.Name, "isActive": z.IsActive, "archived": z.Archived})
	}
	for _, t := range cfg.Tables {
		tables = append(tables, map[string]any{"id": t.ID, "zoneRef": map[string]any{"id": t.ZoneID}, "code": t.Code, "capacity": t.Capacity,
			"archived": t.Archived, "inService": t.InService, "positionX": t.PositionX, "positionY": t.PositionY})
	}
	for _, c := range cfg.Connections {
		connections = append(connections, map[string]any{"zoneRef": map[string]any{"id": c.ZoneID}, "tableARef": map[string]any{"id": c.TableLowID},
			"tableBRef": map[string]any{"id": c.TableHighID}, "isActive": c.IsActive})
	}
	m := map[string]any{"expectedLayoutVersion": cfg.LayoutVersion, "zones": zones, "tables": tables, "connections": connections}
	if edit != nil {
		edit(m)
	}
	data, _ := json.Marshal(m)
	return string(data)
}

func tableRow(m map[string]any, cfg FloorConfiguration, code string) map[string]any {
	for i, t := range cfg.Tables {
		if t.Code == code {
			return m["tables"].([]any)[i].(map[string]any)
		}
	}
	panic("no table " + code)
}

func readConfig(t *testing.T, f fixture, restaurantID string) FloorConfiguration {
	t.Helper()
	cfg, err := f.service.FloorConfiguration(context.Background(), hostUser, restaurantID)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// floorDump captures every configuration and history row to prove no partial write.
func floorDump(t *testing.T, f fixture) string {
	t.Helper()
	var parts []string
	for _, table := range []string{"floor_zones", "dining_tables", "table_connections", "restaurant_floor_state", "seating_assignments",
		"seating_assignment_tables", "floor_configuration_audit", "floor_configuration_snapshots", "service_queues", "queue_entries"} {
		var data string
		if err := f.db.Raw("SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]')::text FROM " + table + " t").Scan(&data).Error; err != nil {
			t.Fatal(err)
		}
		parts = append(parts, table+"="+data)
	}
	return strings.Join(parts, "\n")
}

func configCode(r reply) string { return errorCode(r) }

// newRestaurant adds an empty restaurant with one MANUAL queue granted to hostUser.
func newRestaurant(t *testing.T, f fixture) (string, string) {
	t.Helper()
	restaurant, queue := uuid.NewString(), uuid.NewString()
	for _, q := range []string{
		"INSERT INTO restaurants(id,name,timezone) VALUES ('" + restaurant + "','Setup Bistro','Asia/Bangkok')",
		"INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES ('" + queue + "','" + restaurant + "','Setup queue','S')",
		"INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES ('" + host + "','" + queue + "')",
	} {
		if err := f.db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	return restaurant, queue
}

const keyedPairLayout = `{"expectedLayoutVersion":1,"zones":[{"key":"terrace","name":"Terrace","isActive":true},{"key":"private","name":"Private","isActive":true}],
 "tables":[{"key":"t4","zoneRef":{"key":"terrace"},"code":"T4","capacity":6,"inService":true,"positionX":20,"positionY":50},
 {"key":"t5","zoneRef":{"key":"terrace"},"code":"T5","capacity":4,"inService":true,"positionX":50,"positionY":50},
 {"key":"t7","zoneRef":{"key":"private"},"code":"T7","capacity":8,"inService":true,"positionX":30,"positionY":20}],
 "connections":[{"zoneRef":{"key":"terrace"},"tableARef":{"key":"t4"},"tableBRef":{"key":"t5"},"isActive":true}]}`

// F01: only a configuration-granted Host reads/writes; queue grants are insufficient.
func TestF19ConfigurationPermissions(t *testing.T) {
	f := setup(t)
	provisionTestFloor(t, f)
	hostToken, customerToken := session(t, f, host), session(t, f, customer1)
	queueOnly := grantedHost(t, f, auth.DemoQueueID)
	queueOnlyToken := session(t, f, queueOnly)
	path := configPath(demoRestaurant)
	if r := configRequest(t, f, "GET", path, "", "", false); r.status != 401 {
		t.Fatalf("anonymous %d", r.status)
	}
	for name, token := range map[string]string{"customer": customerToken, "queue-only Host": queueOnlyToken, "ungranted Host": hostToken} {
		if r := configRequest(t, f, "GET", path, token, "", false); r.status != 403 {
			t.Fatalf("%s read %d", name, r.status)
		}
	}
	if r := configRequest(t, f, "GET", "/api/v1/host/restaurants", queueOnlyToken, "", false); r.status != 200 || len(r.body["restaurants"].([]any)) != 0 {
		t.Fatalf("queue-only list %+v", r)
	}
	grant := grantConfiguration(t, f, demoRestaurant, host, false)
	if grant.ActiveBefore || !grant.ActiveAfter || grantConfiguration(t, f, demoRestaurant, host, false).ActiveBefore != true {
		t.Fatalf("grant idempotency %+v", grant)
	}
	read := configRequest(t, f, "GET", path, hostToken, "", false)
	if read.status != 200 || read.body["layoutVersion"].(float64) < 2 || len(read.body["tables"].([]any)) != 7 {
		t.Fatalf("granted read %+v", read)
	}
	if list := configRequest(t, f, "GET", "/api/v1/host/restaurants", hostToken, "", false); len(list.body["restaurants"].([]any)) != 1 {
		t.Fatalf("granted list %+v", list)
	}
	foreign, _ := newRestaurant(t, f)
	if r := configRequest(t, f, "GET", configPath(foreign), hostToken, "", false); r.status != 403 {
		t.Fatalf("foreign restaurant %d", r.status)
	}
	if r := configRequest(t, f, "GET", configPath("not-a-uuid"), hostToken, "", false); r.status != 404 {
		t.Fatalf("malformed id %d", r.status)
	}
	cfg := readConfig(t, f, demoRestaurant)
	body := layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T1")["positionX"] = 33 })
	before := floorDump(t, f)
	for name, r := range map[string]reply{
		"no csrf":    configRequest(t, f, "PUT", path, hostToken, body, false),
		"customer":   configRequest(t, f, "PUT", path, customerToken, body, true),
		"queue-only": configRequest(t, f, "PUT", path, queueOnlyToken, body, true),
		"foreign":    configRequest(t, f, "PUT", configPath(foreign), hostToken, strings.Replace(body, `"expectedLayoutVersion"`, `"expectedLayoutVersion"`, 1), true),
	} {
		if r.status != 403 {
			t.Fatalf("%s write %d %v", name, r.status, r.body)
		}
	}
	bad := httptest.NewRequest("PUT", path, strings.NewReader(body))
	bad.Header.Set("Content-Type", "application/json")
	bad.Header.Set("Cookie", f.auth.CookieName+"="+hostToken)
	bad.Header.Set("Origin", "https://evil.example.test")
	bad.Header.Set("X-CSRF-Token", auth.CSRFToken(hostToken))
	if r := send(t, f, bad); r.status != 403 || configCode(r) != "CSRF_REJECTED" {
		t.Fatalf("foreign origin %+v", r)
	}
	if floorDump(t, f) != before {
		t.Fatal("denied write changed data")
	}
	// There is no HTTP self-grant or grant-another-Host route.
	for _, p := range []string{"/api/v1/host/restaurants/" + demoRestaurant + "/configuration-grants", "/api/v1/host/restaurants/" + demoRestaurant + "/grants"} {
		if r := configRequest(t, f, "POST", p, hostToken, `{"userId":"`+queueOnly+`"}`, true); r.status < 400 {
			t.Fatalf("grant route %s %d", p, r.status)
		}
	}
	if n := countSQL(t, f, "SELECT count(*) FROM restaurant_configuration_grants"); n != 1 {
		t.Fatalf("grants %d", n)
	}
	if r := configRequest(t, f, "PUT", path, hostToken, body, true); r.status != 200 {
		t.Fatalf("granted write %+v", r)
	}
	grantConfiguration(t, f, demoRestaurant, host, true)
	if r := configRequest(t, f, "GET", path, hostToken, "", false); r.status != 403 {
		t.Fatalf("revoked read %d", r.status)
	}
	if _, err := ProvisionConfigurationGrant(context.Background(), f.db, ConfigurationGrantOptions{RestaurantID: demoRestaurant, HostID: customer1, Database: currentDatabase(t, f)}); !errors.Is(err, ErrConfigurationGrant) {
		t.Fatalf("customer grant %v", err)
	}
	if _, err := ProvisionConfigurationGrant(context.Background(), f.db, ConfigurationGrantOptions{RestaurantID: demoRestaurant, HostID: host, Database: "wrong_db"}); !errors.Is(err, ErrConfigurationGrant) {
		t.Fatalf("db confirmation %v", err)
	}
	if _, err := ProvisionConfigurationGrant(context.Background(), f.db, ConfigurationGrantOptions{RestaurantID: demoRestaurant, HostID: host, Database: currentDatabase(t, f), Environment: "production"}); !errors.Is(err, ErrConfigurationGrant) {
		t.Fatalf("production consent %v", err)
	}
}

// F02: keyed creation of the approved T4(6)+T5(4) pair persists across a fresh
// service instance; ten people qualify on the pair and never on lone T7.
func TestF19CreateApprovedPairAndPersist(t *testing.T) {
	f := setup(t)
	restaurant, queue := newRestaurant(t, f)
	grantConfiguration(t, f, restaurant, host, false)
	token := session(t, f, host)
	r := configRequest(t, f, "PUT", configPath(restaurant), token, keyedPairLayout, true)
	if r.status != 200 {
		t.Fatalf("create %+v", r)
	}
	var cfg FloorConfiguration
	data, _ := json.Marshal(r.body)
	json.Unmarshal(data, &cfg)
	if cfg.LayoutVersion != 2 || len(cfg.Zones) != 2 || len(cfg.Tables) != 3 || len(cfg.Connections) != 1 || cfg.Created == nil || len(cfg.Created.Tables) != 3 || len(cfg.Created.Zones) != 2 {
		t.Fatalf("committed %+v", cfg)
	}
	ids := map[string]string{}
	for _, c := range cfg.Created.Tables {
		ids[c.Key] = c.ID
	}
	for _, table := range cfg.Tables {
		if ids[strings.ToLower(table.Code)] != table.ID || table.Status != "AVAILABLE" || !table.InService {
			t.Fatalf("key mapping/status %+v", table)
		}
	}
	if countSQL(t, f, "SELECT count(*) FROM floor_configuration_audit WHERE restaurant_id=? AND action='UPDATE_LAYOUT' AND layout_version=2 AND actor_id=?", restaurant, host) != 1 ||
		countSQL(t, f, "SELECT count(*) FROM floor_configuration_snapshots WHERE restaurant_id=? AND layout_version=2 AND jsonb_array_length(tables)=3", restaurant) != 1 {
		t.Fatal("audit/snapshot not recorded atomically")
	}
	if countSQL(t, f, "SELECT count(*) FROM table_connections WHERE restaurant_id=? AND approved_by=? AND is_active", restaurant, host) != 1 {
		t.Fatal("approval not attributed")
	}
	// Replaying the same keyed body is now stale: IDs are assigned exactly once.
	if again := configRequest(t, f, "PUT", configPath(restaurant), token, keyedPairLayout, true); again.status != 409 || configCode(again) != "STALE_LAYOUT" {
		t.Fatalf("repeat %+v", again)
	}
	if countSQL(t, f, "SELECT count(*) FROM dining_tables WHERE restaurant_id=?", restaurant) != 3 {
		t.Fatal("duplicate tables")
	}
	// Restart: a fresh service and HTTP stack over the same database.
	restarted := NewService(NewRepository(f.db))
	again, err := restarted.FloorConfiguration(context.Background(), hostUser, restaurant)
	if err != nil {
		t.Fatal(err)
	}
	again.Created, cfg.Created = nil, nil
	if a, b := mustJSON(again), mustJSON(cfg); a != b {
		t.Fatalf("restart\n%s\n%s", a, b)
	}
	if mode(t, f, queue) != "MANUAL" {
		t.Fatal("saving a layout enabled seating")
	}
	act, err := f.service.ActivateSeating(context.Background(), hostUser, queue, EnableSeatingRequest{ExpectedLayoutVersion: 2, IdempotencyKey: uuid.NewString()})
	if err != nil || act.OperationsMode != "SEATING" {
		t.Fatalf("activate %+v %v", act, err)
	}
	entry := waitingEntry(t, f, queue, 1, time.Now().Add(-time.Minute))
	f.db.Exec("UPDATE queue_entries SET party_size=10 WHERE id=?", entry)
	pair := []string{ids["t4"], ids["t5"]}
	preview, err := f.service.Matching(context.Background(), hostUser, queue, pair, "")
	if err != nil || len(preview.Candidates) != 1 || preview.Candidates[0].TotalSeats != 10 || preview.Entry == nil || preview.Entry.ID != entry {
		t.Fatalf("T4+T5 for ten %+v %v", preview, err)
	}
	lone, err := f.service.Matching(context.Background(), hostUser, queue, []string{ids["t7"]}, "")
	if err != nil || len(lone.Candidates) != 0 {
		t.Fatalf("T7 alone must not qualify for ten: %+v %v", lone, err)
	}
	if _, err := f.service.Matching(context.Background(), hostUser, queue, []string{ids["t4"], ids["t7"]}, ""); !isMatch(err, "TABLES_NOT_CONNECTED") {
		t.Fatalf("unconnected %v", err)
	}
	held := mustHoldOn(t, f, queue, entry, pair)
	if len(held.Assignment.TableIDs) != 2 {
		t.Fatalf("hold %+v", held)
	}
}

func mustJSON(v any) string { data, _ := json.Marshal(v); return string(data) }
func isMatch(err error, code string) bool {
	var me matchError
	return errors.As(err, &me) && string(me) == code
}
func mustHoldOn(t *testing.T, f fixture, queue, entry string, ids []string) SeatingResult {
	t.Helper()
	p, err := f.service.Matching(context.Background(), hostUser, queue, ids, "")
	if err != nil || len(p.Candidates) != 1 {
		t.Fatalf("preview %+v %v", p, err)
	}
	out, err := f.service.CallHold(context.Background(), hostUser, queue, CallHoldRequest{EntryID: entry, TableIDs: p.Candidates[0].TableIDs, ExpectedLayoutVersion: p.LayoutVersion,
		ExpectedEntryVersion: *p.EntryVersion, ExpectedTableVersions: p.Candidates[0].TableVersions, IdempotencyKey: uuid.NewString(), SelectionReason: p.Candidates[0].SelectionReason})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// F03: invalid edits return 400 with no partial write; isolated tables are fine.
func TestF19InvalidEditsRollBack(t *testing.T) {
	f := setup(t)
	provisionTestFloor(t, f)
	grantConfiguration(t, f, demoRestaurant, host, false)
	token := session(t, f, host)
	cfg := readConfig(t, f, demoRestaurant)
	before := floorDump(t, f)
	edits := map[string]func(m map[string]any){
		"capacity 9":     func(m map[string]any) { tableRow(m, cfg, "T4")["capacity"] = 9 },
		"fraction":       func(m map[string]any) { tableRow(m, cfg, "T4")["capacity"] = 4.5 },
		"position":       func(m map[string]any) { tableRow(m, cfg, "T4")["positionX"] = 101 },
		"duplicate code": func(m map[string]any) { tableRow(m, cfg, "T5")["code"] = "t4" },
		"omitted table":  func(m map[string]any) { m["tables"] = m["tables"].([]any)[1:] },
		"cross zone edge": func(m map[string]any) {
			m["connections"] = append(m["connections"].([]any), map[string]any{"zoneRef": map[string]any{"id": tableRow(m, cfg, "T4")["zoneRef"].(map[string]any)["id"]},
				"tableARef": map[string]any{"id": tableRow(m, cfg, "T4")["id"]}, "tableBRef": map[string]any{"id": tableRow(m, cfg, "T7")["id"]}, "isActive": true})
		},
		"self edge": func(m map[string]any) {
			c := m["connections"].([]any)[0].(map[string]any)
			c["tableBRef"] = c["tableARef"]
		},
		"server status": func(m map[string]any) { tableRow(m, cfg, "T4")["status"] = "OCCUPIED" },
		"new key and bad ref": func(m map[string]any) {
			m["tables"] = append(m["tables"].([]any), map[string]any{"key": "t8", "zoneRef": map[string]any{"key": "missing"}, "code": "T8", "capacity": 2, "inService": true, "positionX": 1, "positionY": 1})
		},
	}
	for name, edit := range edits {
		r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, edit), true)
		if r.status != 400 || configCode(r) != "VALIDATION_ERROR" || r.body["error"].(map[string]any)["message"] == "" {
			t.Fatalf("%s: %+v", name, r)
		}
		if strings.Contains(mustJSON(r.body), "SQL") || strings.Contains(mustJSON(r.body), "pq:") {
			t.Fatalf("%s leaked internals", name)
		}
	}
	if r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, "{", true); r.status != 400 {
		t.Fatalf("malformed %d", r.status)
	}
	if floorDump(t, f) != before {
		t.Fatal("rejected edits wrote data")
	}
	// A new isolated table (no edges) is valid; so is atomically swapping two codes.
	ok := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) {
		m["tables"] = append(m["tables"].([]any), map[string]any{"key": "t8", "zoneRef": tableRow(m, cfg, "T7")["zoneRef"], "code": "T8", "capacity": 2, "inService": true, "positionX": 60, "positionY": 60})
		tableRow(m, cfg, "T1")["code"], tableRow(m, cfg, "T2")["code"] = "T2", "T1"
	}), true)
	if ok.status != 200 || ok.body["layoutVersion"].(float64) != float64(cfg.LayoutVersion+1) {
		t.Fatalf("isolated table/swap %+v", ok)
	}
}

// F04: busy members refuse destructive edits in every operational state; a
// position-only edit is accepted, increments the layout and keeps membership.
func TestF19BusyTablesAndHistoricalLabels(t *testing.T) {
	f, request := seatingFixture(t)
	grantConfiguration(t, f, demoRestaurant, host, false)
	token := session(t, f, host)
	held := mustHold(t, f, request)
	attempt := func(state string) {
		t.Helper()
		cfg := readConfig(t, f, demoRestaurant)
		before := floorDump(t, f)
		for name, edit := range map[string]func(m map[string]any){
			"archive": func(m map[string]any) { tableRow(m, cfg, "T4")["archived"] = true },
			"archive zone": func(m map[string]any) {
				for i, z := range cfg.Zones {
					if z.Name == "Terrace" {
						m["zones"].([]any)[i].(map[string]any)["archived"] = true
					}
				}
			},
			"capacity":     func(m map[string]any) { tableRow(m, cfg, "T4")["capacity"] = 5 },
			"code":         func(m map[string]any) { tableRow(m, cfg, "T5")["code"] = "T5X" },
			"out":          func(m map[string]any) { tableRow(m, cfg, "T4")["inService"] = false },
			"edge":         func(m map[string]any) { setEdge(m, cfg, "T4", "T5", false) },
			"zone disable": func(m map[string]any) { setZone(m, cfg, "Terrace", false) },
		} {
			r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, edit), true)
			if r.status != 409 || configCode(r) != "TABLE_BUSY" {
				t.Fatalf("%s %s: %+v", state, name, r)
			}
		}
		if floorDump(t, f) != before {
			t.Fatalf("%s busy refusal wrote data", state)
		}
	}
	attempt("HELD")
	// Queue actions holding the previous layout version must refetch after any edit.
	cfg := readConfig(t, f, demoRestaurant)
	moved := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T4")["positionX"] = 41.5 }), true)
	if moved.status != 200 || int64(moved.body["layoutVersion"].(float64)) != cfg.LayoutVersion+1 {
		t.Fatalf("position-only %+v", moved)
	}
	if n := countSQL(t, f, "SELECT count(*) FROM seating_assignment_tables WHERE assignment_id=? AND released_at IS NULL", held.Assignment.ID); n != 2 {
		t.Fatalf("membership changed %d", n)
	}
	if tableStates(t, f, held.Assignment.TableIDs, "HELD") != 2 {
		t.Fatal("position edit changed operational state")
	}
	seated, err := f.service.Seat(context.Background(), hostUser, auth.DemoQueueID, held.Assignment.ID, ActionVersion{ExpectedVersion: held.Assignment.Version, IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	attempt("OCCUPIED")
	dirty := mustStep(t, f, "checkout", seated.Assignment)
	attempt("DIRTY")
	cleaning := mustStep(t, f, "start-cleaning", dirty.Assignment)
	attempt("CLEANING")
	mustStep(t, f, "finish-cleaning", cleaning.Assignment)
	// Released: rename is allowed, history keeps the label the group used.
	cfg = readConfig(t, f, demoRestaurant)
	renamed := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T4")["code"] = "T4-Patio" }), true)
	if renamed.status != 200 {
		t.Fatalf("idle rename %+v", renamed)
	}
	var labels []string
	f.db.Raw("SELECT table_code_snapshot FROM seating_assignment_tables WHERE assignment_id=? ORDER BY table_code_snapshot", held.Assignment.ID).Scan(&labels)
	if strings.Join(labels, ",") != "T4,T5" {
		t.Fatalf("historical labels %v", labels)
	}
	history, err := f.service.OperationsHistory(context.Background(), hostUser, auth.DemoQueueID, historyRange(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range history.Items {
		if strings.Contains(strings.Join(item.TableCodes, ","), "Patio") {
			t.Fatalf("history rewrote label: %+v", item)
		}
	}
	// A table with seating history cannot move zones; it is retired instead.
	cfg = readConfig(t, f, demoRestaurant)
	r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) {
		setEdge(m, cfg, "T4-Patio", "T5", false)
		tableRow(m, cfg, "T4-Patio")["zoneRef"] = map[string]any{"id": zoneID(cfg, "Main")}
	}), true)
	if r.status != 409 || configCode(r) != "HISTORY_PROTECTED" {
		t.Fatalf("history move %+v", r)
	}
	if n := countSQL(t, f, "SELECT count(*) FROM seating_assignments WHERE id=?", held.Assignment.ID); n != 1 {
		t.Fatal("history deleted")
	}
}

func zoneID(cfg FloorConfiguration, name string) string {
	for _, z := range cfg.Zones {
		if z.Name == name {
			return z.ID
		}
	}
	panic(name)
}
func tableID(cfg FloorConfiguration, code string) string {
	for _, t := range cfg.Tables {
		if t.Code == code {
			return t.ID
		}
	}
	panic(code)
}
func setEdge(m map[string]any, cfg FloorConfiguration, a, b string, active bool) {
	low, high := pairKey(tableID(cfg, a), tableID(cfg, b))
	for i, c := range cfg.Connections {
		if c.TableLowID == low && c.TableHighID == high {
			m["connections"].([]any)[i].(map[string]any)["isActive"] = active
			return
		}
	}
	panic("edge")
}
func setZone(m map[string]any, cfg FloorConfiguration, name string, active bool) {
	for i, z := range cfg.Zones {
		if z.Name == name {
			m["zones"].([]any)[i].(map[string]any)["isActive"] = active
		}
	}
}
func historyRange(t *testing.T) operationQuery {
	t.Helper()
	today := time.Now().In(time.FixedZone("ICT", 7*3600)).Format(time.DateOnly)
	q, err := parseOperationQuery([][2]string{{"from", today}, {"to", today}, {"limit", "50"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// F05: one winner for same-version writers; a layout edit racing a call leaves
// either the hold or the edit, never a partial group or invalid claim.
func TestF19ConcurrentWritersAndCallRace(t *testing.T) {
	f := setup(t)
	provisionTestFloor(t, f)
	grantConfiguration(t, f, demoRestaurant, host, false)
	token := session(t, f, host)
	cfg := readConfig(t, f, demoRestaurant)
	bodies := []string{
		layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T1")["positionX"] = 11 }),
		layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T2")["capacity"] = 3 }),
	}
	results := make([]reply, 2)
	var wg sync.WaitGroup
	for i := range bodies {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = configRequest(t, f, "PUT", configPath(demoRestaurant), token, bodies[i], true)
		}(i)
	}
	wg.Wait()
	wins, stale := 0, 0
	for _, r := range results {
		switch {
		case r.status == 200:
			wins++
		case r.status == 409 && configCode(r) == "STALE_LAYOUT":
			stale++
		default:
			t.Fatalf("writer %+v", r)
		}
	}
	if wins != 1 || stale != 1 || readConfig(t, f, demoRestaurant).LayoutVersion != cfg.LayoutVersion+1 {
		t.Fatalf("wins %d stale %d", wins, stale)
	}
	if countSQL(t, f, "SELECT count(*) FROM floor_configuration_audit") != 1 {
		t.Fatal("loser wrote audit")
	}

	for round := 0; round < 3; round++ {
		f, request := seatingFixture(t)
		grantConfiguration(t, f, demoRestaurant, host, false)
		token := session(t, f, host)
		cfg := readConfig(t, f, demoRestaurant)
		retire := layoutBody(cfg, func(m map[string]any) { setEdge(m, cfg, "T4", "T5", false) })
		var holdErr error
		var edit reply
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, holdErr = f.service.CallHold(context.Background(), hostUser, auth.DemoQueueID, request)
		}()
		go func() {
			defer wg.Done()
			edit = configRequest(t, f, "PUT", configPath(demoRestaurant), token, retire, true)
		}()
		wg.Wait()
		held := countSQL(t, f, "SELECT count(*) FROM seating_assignments WHERE status='HELD'")
		claims := countSQL(t, f, "SELECT count(*) FROM seating_assignment_tables WHERE released_at IS NULL")
		active := countSQL(t, f, "SELECT count(*) FROM table_connections WHERE is_active AND (table_low_id IN ? OR table_high_id IN ?)", request.TableIDs, request.TableIDs)
		switch {
		case holdErr == nil && edit.status == 409 && configCode(edit) == "TABLE_BUSY":
			if held != 1 || claims != 2 || tableStates(t, f, request.TableIDs, "HELD") != 2 {
				t.Fatalf("hold winner left partial group: held %d claims %d", held, claims)
			}
			t.Logf("round %d: call won, layout edit refused TABLE_BUSY", round)
		// The call rechecks the committed graph: a retired edge is refused as
		// disconnected (or the old layout version as stale); never a partial hold.
		case (isMatch(holdErr, "STALE_PREVIEW") || isMatch(holdErr, "TABLES_NOT_CONNECTED")) && edit.status == 200:
			if held != 0 || claims != 0 || tableStates(t, f, request.TableIDs, "AVAILABLE") != 2 || active != 1 {
				t.Fatalf("edit winner left claims: held %d claims %d edges %d", held, claims, active)
			}
			t.Logf("round %d: layout edit won, call refused %v", round, holdErr)
		default:
			t.Fatalf("round %d unexpected outcome hold=%v edit=%+v", round, holdErr, edit)
		}
	}
}

// F06: separate activation with grants, version, idempotency and CALLED guards.
func TestF19WebSeatingActivation(t *testing.T) {
	f := setup(t)
	provisionTestFloor(t, f)
	token := session(t, f, host)
	cfg := FloorConfiguration{}
	activate := func(body string) reply {
		return configRequest(t, f, "POST", hostPath(auth.DemoQueueID, "/enable-seating"), token, body, true)
	}
	body := func(version int64, key string) string {
		return `{"expectedLayoutVersion":` + mustJSON(version) + `,"idempotencyKey":"` + key + `"}`
	}
	// Queue grant alone is not enough.
	if r := activate(body(2, uuid.NewString())); r.status != 403 {
		t.Fatalf("no configuration grant %+v", r)
	}
	grantConfiguration(t, f, demoRestaurant, host, false)
	cfg = readConfig(t, f, demoRestaurant)
	// Configuration grant without the queue grant is not enough either.
	other := grantedHost(t, f, auth.DemoQueueID)
	grantConfiguration(t, f, demoRestaurant, other, false)
	f.db.Exec("DELETE FROM operator_queue_permissions WHERE user_id=?", other)
	if r := configRequest(t, f, "POST", hostPath(auth.DemoQueueID, "/enable-seating"), session(t, f, other), body(cfg.LayoutVersion, uuid.NewString()), true); r.status != 403 {
		t.Fatalf("no queue grant %+v", r)
	}
	for name, b := range map[string]string{"unknown": `{"expectedLayoutVersion":1,"idempotencyKey":"` + uuid.NewString() + `","x":1}`,
		"bad key": body(cfg.LayoutVersion, "nope"), "zero": body(0, uuid.NewString()), "empty": ""} {
		if r := activate(b); r.status != 400 {
			t.Fatalf("%s %+v", name, r)
		}
	}
	if r := configRequest(t, f, "POST", hostPath(auth.DemoQueueID, "/enable-seating"), token, body(cfg.LayoutVersion, uuid.NewString()), false); r.status != 403 {
		t.Fatalf("csrf %d", r.status)
	}
	// Active CALLED ticket refuses activation and leaves the queue unchanged.
	waitingEntry(t, f, auth.DemoQueueID, 1, time.Now().Add(-2*time.Minute))
	waiting := waitingEntry(t, f, auth.DemoQueueID, 2, time.Now().Add(-time.Minute))
	called, err := f.service.CallNext(context.Background(), hostUser, auth.DemoQueueID)
	if err != nil {
		t.Fatal(err)
	}
	if r := activate(body(cfg.LayoutVersion, uuid.NewString())); r.status != 409 || configCode(r) != "CALL_IN_PROGRESS" || mode(t, f, auth.DemoQueueID) != "MANUAL" {
		t.Fatalf("called %+v", r)
	}
	if _, err := f.service.Complete(context.Background(), hostUser, auth.DemoQueueID, called.ID); err != nil {
		t.Fatal(err)
	}
	if r := activate(body(cfg.LayoutVersion-1, uuid.NewString())); r.status != 409 || configCode(r) != "STALE_LAYOUT" {
		t.Fatalf("stale %+v", r)
	}
	beforeEntries := entrySnapshot(t, f)
	key := uuid.NewString()
	first := activate(body(cfg.LayoutVersion, key))
	if first.status != 200 || first.body["operationsMode"] != "SEATING" || mode(t, f, auth.DemoQueueID) != "SEATING" {
		t.Fatalf("activate %+v", first)
	}
	if !jsonEqual(entrySnapshot(t, f), beforeEntries) {
		t.Fatal("activation changed tickets")
	}
	if countSQL(t, f, "SELECT count(*) FROM floor_configuration_audit WHERE action='ENABLE_SEATING' AND queue_id=? AND actor_id=?", auth.DemoQueueID, host) != 1 {
		t.Fatal("activation audit missing")
	}
	if again := activate(body(cfg.LayoutVersion, key)); again.status != 200 || mustJSON(again.body) != mustJSON(first.body) {
		t.Fatalf("replay %+v", again)
	}
	if conflict := activate(body(cfg.LayoutVersion+5, key)); conflict.status != 409 || configCode(conflict) != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("changed intent %+v", conflict)
	}
	if noop := activate(body(cfg.LayoutVersion+5, uuid.NewString())); noop.status != 200 || noop.body["operationsMode"] != "SEATING" {
		t.Fatalf("already seating %+v", noop)
	}
	if countSQL(t, f, "SELECT count(*) FROM floor_configuration_audit WHERE action='ENABLE_SEATING'") != 1 {
		t.Fatal("no-op/replay wrote audit")
	}
	for _, p := range []string{"/disable-seating", "/enable-manual"} {
		if r := configRequest(t, f, "POST", hostPath(auth.DemoQueueID, p), token, "{}", true); r.status < 400 {
			t.Fatalf("%s %d", p, r.status)
		}
	}
	_ = waiting
	// Invalid floor: a restaurant with no usable table cannot activate.
	restaurant, queue := newRestaurant(t, f)
	grantConfiguration(t, f, restaurant, host, false)
	if r := configRequest(t, f, "POST", hostPath(queue, "/enable-seating"), token, body(1, uuid.NewString()), true); r.status != 409 || configCode(r) != "FLOOR_NOT_READY" {
		t.Fatalf("no floor %+v", r)
	}
	inactive := `{"expectedLayoutVersion":1,"zones":[{"key":"closed","name":"Closed","isActive":false}],"tables":[{"key":"t1","zoneRef":{"key":"closed"},"code":"T1","capacity":2,"inService":false,"positionX":1,"positionY":1}],"connections":[]}`
	if r := configRequest(t, f, "PUT", configPath(restaurant), token, inactive, true); r.status != 200 {
		t.Fatalf("inactive layout %+v", r)
	}
	if r := configRequest(t, f, "POST", hostPath(queue, "/enable-seating"), token, body(2, uuid.NewString()), true); r.status != 409 || configCode(r) != "FLOOR_NOT_READY" || mode(t, f, queue) != "MANUAL" {
		t.Fatalf("inactive floor %+v", r)
	}
}

func jsonEqual(a, b any) bool { return mustJSON(a) == mustJSON(b) }

// F07: an audit (or snapshot) failure rolls back the whole edit or activation.
func TestF19AuditFailureRollsBack(t *testing.T) {
	f := setup(t)
	provisionTestFloor(t, f)
	grantConfiguration(t, f, demoRestaurant, host, false)
	token := session(t, f, host)
	cfg := readConfig(t, f, demoRestaurant)
	if err := f.db.Exec(`CREATE FUNCTION fail_config_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected audit failure'; END $$;
 CREATE TRIGGER fail_config_audit BEFORE INSERT ON floor_configuration_audit FOR EACH ROW EXECUTE FUNCTION fail_config_audit();`).Error; err != nil {
		t.Fatal(err)
	}
	before := floorDump(t, f)
	r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) {
		tableRow(m, cfg, "T1")["code"] = "T1-New"
		m["tables"] = append(m["tables"].([]any), map[string]any{"key": "t9", "zoneRef": tableRow(m, cfg, "T1")["zoneRef"], "code": "T9", "capacity": 2, "inService": true, "positionX": 5, "positionY": 5})
	}), true)
	if r.status != 500 || strings.Contains(mustJSON(r.body), "injected") {
		t.Fatalf("audit failure %+v", r)
	}
	if r := configRequest(t, f, "POST", hostPath(auth.DemoQueueID, "/enable-seating"), token, `{"expectedLayoutVersion":`+mustJSON(cfg.LayoutVersion)+`,"idempotencyKey":"`+uuid.NewString()+`"}`, true); r.status != 500 {
		t.Fatalf("activation audit failure %+v", r)
	}
	if floorDump(t, f) != before || countSQL(t, f, "SELECT count(*) FROM operation_requests") != 0 {
		t.Fatal("audit failure left a partial write")
	}
	f.db.Exec("DROP TRIGGER fail_config_audit ON floor_configuration_audit")
	if err := f.db.Exec(`CREATE TRIGGER fail_snapshot BEFORE INSERT ON floor_configuration_snapshots FOR EACH ROW EXECUTE FUNCTION fail_config_audit()`).Error; err != nil {
		t.Fatal(err)
	}
	if r := configRequest(t, f, "PUT", configPath(demoRestaurant), token, layoutBody(cfg, func(m map[string]any) { tableRow(m, cfg, "T1")["positionX"] = 9 }), true); r.status != 500 {
		t.Fatalf("snapshot failure %+v", r)
	}
	if floorDump(t, f) != before {
		t.Fatal("snapshot failure left a partial write")
	}
}

func TestF19ArchiveAndPausePersistWithoutLosingConnections(t *testing.T) {
	f := setup(t)
	restaurant, queue := newRestaurant(t, f)
	grantConfiguration(t, f, restaurant, host, false)
	token := session(t, f, host)
	if r := configRequest(t, f, "PUT", configPath(restaurant), token, keyedPairLayout, true); r.status != 200 {
		t.Fatal(r.status)
	}
	cfg := readConfig(t, f, restaurant)
	write := func(edit func(map[string]any)) {
		t.Helper()
		r := configRequest(t, f, "PUT", configPath(restaurant), token, layoutBody(cfg, edit), true)
		if r.status != 200 {
			t.Fatalf("save %d %v", r.status, r.body)
		}
		cfg = readConfig(t, f, restaurant)
	}
	write(func(m map[string]any) { setZone(m, cfg, "Terrace", false) })
	for _, tab := range cfg.Tables {
		if tab.Code == "T4" && (!tab.InService || tab.Status != "OUT_OF_SERVICE") {
			t.Fatalf("paused preference %+v", tab)
		}
	}
	if !cfg.Connections[0].IsActive {
		t.Fatal("lost configured connection")
	}
	write(func(m map[string]any) { setZone(m, cfg, "Terrace", true) })
	for _, tab := range cfg.Tables {
		if tab.Code == "T4" && tab.Status != "AVAILABLE" {
			t.Fatal("not restored")
		}
	}
	write(func(m map[string]any) { tableRow(m, cfg, "T4")["archived"] = true })
	snap, err := f.service.repository.floorSnapshot(context.Background(), queue)
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range snap.Zones {
		for _, tab := range z.Tables {
			if tab.Code == "T4" {
				t.Fatal("archived table on working floor")
			}
		}
	}
	if len(cfg.Tables) != 3 || len(cfg.Connections) != 1 {
		t.Fatal("history/config removed")
	}
	write(func(m map[string]any) { tableRow(m, cfg, "T4")["archived"] = false })
	write(func(m map[string]any) {
		for i, z := range cfg.Zones {
			if z.Name == "Terrace" {
				m["zones"].([]any)[i].(map[string]any)["archived"] = true
			}
		}
	})
	snap, err = f.service.repository.floorSnapshot(context.Background(), queue)
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range snap.Zones {
		if z.Name == "Terrace" {
			t.Fatal("archived zone on floor")
		}
	}
	write(func(m map[string]any) {
		for i, z := range cfg.Zones {
			if z.Name == "Terrace" {
				m["zones"].([]any)[i].(map[string]any)["archived"] = false
			}
		}
	})
	if !cfg.Connections[0].IsActive {
		t.Fatal("restore lost connection")
	}
	// A new service reads the same persistent archive/configuration state.
	fresh, err := NewService(NewRepository(f.db)).FloorConfiguration(context.Background(), hostUser, restaurant)
	if err != nil || len(fresh.Tables) != 3 {
		t.Fatalf("fresh read %v", err)
	}
}
