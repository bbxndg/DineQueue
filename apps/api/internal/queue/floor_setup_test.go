package queue

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const (
	zoneT = "00000000-0000-4000-8000-0000000000a1"
	zoneP = "00000000-0000-4000-8000-0000000000a2"
	tabT4 = "00000000-0000-4000-8000-0000000000b4"
	tabT5 = "00000000-0000-4000-8000-0000000000b5"
	tabT7 = "00000000-0000-4000-8000-0000000000b7"
)

func setupState() configurationState {
	return configurationState{
		zones: []ConfigZone{{ID: zoneP, Name: "Private", IsActive: true}, {ID: zoneT, Name: "Terrace", IsActive: true}},
		tables: []ConfigTable{
			{ID: tabT4, ZoneID: zoneT, Code: "T4", Capacity: 6, Status: "AVAILABLE", InService: true, PositionX: 20, PositionY: 50, Version: 1},
			{ID: tabT5, ZoneID: zoneT, Code: "T5", Capacity: 4, Status: "AVAILABLE", InService: true, PositionX: 50, PositionY: 50, Version: 1},
			{ID: tabT7, ZoneID: zoneP, Code: "T7", Capacity: 8, Status: "AVAILABLE", InService: true, PositionX: 20, PositionY: 20, Version: 1},
		},
		connections: []ConfigConnection{{ZoneID: zoneT, TableLowID: tabT4, TableHighID: tabT5, IsActive: true}},
	}
}

// body renders the current state as a PUT body, then applies edits.
func setupBody(edit func(m map[string]any)) []byte {
	ref := func(id string) map[string]any { return map[string]any{"id": id} }
	m := map[string]any{"expectedLayoutVersion": 4,
		"zones": []any{
			map[string]any{"id": zoneP, "name": "Private", "isActive": true},
			map[string]any{"id": zoneT, "name": "Terrace", "isActive": true}},
		"tables": []any{
			map[string]any{"id": tabT4, "zoneRef": ref(zoneT), "code": "T4", "capacity": 6, "inService": true, "positionX": 20, "positionY": 50},
			map[string]any{"id": tabT5, "zoneRef": ref(zoneT), "code": "T5", "capacity": 4, "inService": true, "positionX": 50, "positionY": 50},
			map[string]any{"id": tabT7, "zoneRef": ref(zoneP), "code": "T7", "capacity": 8, "inService": true, "positionX": 20, "positionY": 20}},
		"connections": []any{map[string]any{"zoneRef": ref(zoneT), "tableARef": ref(tabT5), "tableBRef": ref(tabT4), "isActive": true}},
	}
	if edit != nil {
		edit(m)
	}
	data, _ := json.Marshal(m)
	return data
}
func row(m map[string]any, list string, i int) map[string]any {
	return m[list].([]any)[i].(map[string]any)
}

func sequentialIDs() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
}

func plan(t *testing.T, state configurationState, body []byte) (configurationPlan, error) {
	t.Helper()
	update, err := ParseFloorConfigurationUpdate(body)
	if err != nil {
		return configurationPlan{}, err
	}
	return planConfiguration(state, update, sequentialIDs())
}

func status(err error) int {
	var ce ConfigError
	if errors.As(err, &ce) {
		return ce.Status
	}
	return 0
}

func TestF19ParseRejectsInvalidShapes(t *testing.T) {
	cases := map[string]string{
		"empty":            ``,
		"array":            `[]`,
		"duplicate key":    `{"expectedLayoutVersion":1,"expectedLayoutVersion":2,"zones":[],"tables":[],"connections":[]}`,
		"unknown field":    `{"expectedLayoutVersion":1,"zones":[],"tables":[],"connections":[],"extra":1}`,
		"missing field":    `{"expectedLayoutVersion":1,"zones":[],"tables":[]}`,
		"version zero":     `{"expectedLayoutVersion":0,"zones":[],"tables":[],"connections":[]}`,
		"version fraction": `{"expectedLayoutVersion":1.5,"zones":[],"tables":[],"connections":[]}`,
		"version string":   `{"expectedLayoutVersion":"1","zones":[],"tables":[],"connections":[]}`,
		"null zones":       `{"expectedLayoutVersion":1,"zones":null,"tables":[],"connections":[]}`,
		"trailing":         `{"expectedLayoutVersion":1,"zones":[],"tables":[],"connections":[]} {}`,
	}
	for name, body := range cases {
		if _, err := ParseFloorConfigurationUpdate([]byte(body)); status(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseFloorConfigurationUpdate([]byte(`{"expectedLayoutVersion":1,"zones":[],"tables":[],"connections":[]}`)); err != nil {
		t.Fatalf("empty layout must parse: %v", err)
	}
	big := `{"expectedLayoutVersion":1,"zones":[],"tables":[],"connections":[],"pad":"` + strings.Repeat("x", maxConfigurationBody) + `"}`
	if _, err := ParseFloorConfigurationUpdate([]byte(big)); status(err) != 400 {
		t.Fatal("oversized body accepted")
	}
}

// F03: invalid capacities, positions, labels, refs, server-owned fields and limits.
func TestF19ParseRejectsInvalidRows(t *testing.T) {
	edits := map[string]func(m map[string]any){
		"capacity 0":        func(m map[string]any) { row(m, "tables", 0)["capacity"] = 0 },
		"capacity 9":        func(m map[string]any) { row(m, "tables", 0)["capacity"] = 9 },
		"capacity fraction": func(m map[string]any) { row(m, "tables", 0)["capacity"] = 4.5 },
		"capacity string":   func(m map[string]any) { row(m, "tables", 0)["capacity"] = "4" },
		"position negative": func(m map[string]any) { row(m, "tables", 0)["positionX"] = -0.1 },
		"position over":     func(m map[string]any) { row(m, "tables", 0)["positionY"] = 100.01 },
		"position string":   func(m map[string]any) { row(m, "tables", 0)["positionY"] = "50" },
		"blank code":        func(m map[string]any) { row(m, "tables", 0)["code"] = "   " },
		"long code":         func(m map[string]any) { row(m, "tables", 0)["code"] = strings.Repeat("T", 21) },
		"control code":      func(m map[string]any) { row(m, "tables", 0)["code"] = "T\n4" },
		"long zone":         func(m map[string]any) { row(m, "zones", 0)["name"] = strings.Repeat("Z", 101) },
		"status field":      func(m map[string]any) { row(m, "tables", 0)["status"] = "AVAILABLE" },
		"version field":     func(m map[string]any) { row(m, "tables", 0)["version"] = 1 },
		"id and key":        func(m map[string]any) { row(m, "tables", 0)["key"] = "t4" },
		"bad key":           func(m map[string]any) { delete(row(m, "tables", 0), "id"); row(m, "tables", 0)["key"] = "Bad_Key" },
		"bad uuid":          func(m map[string]any) { row(m, "tables", 0)["id"] = "not-a-uuid" },
		"ref both":          func(m map[string]any) { row(m, "tables", 0)["zoneRef"] = map[string]any{"id": zoneT, "key": "z"} },
		"ref null":          func(m map[string]any) { row(m, "tables", 0)["zoneRef"] = nil },
		"inService string":  func(m map[string]any) { row(m, "tables", 0)["inService"] = "true" },
		"connection extra":  func(m map[string]any) { row(m, "connections", 0)["approvedBy"] = "x" },
		"too many zones": func(m map[string]any) {
			for i := 0; i < maxConfigZones; i++ {
				m["zones"] = append(m["zones"].([]any), map[string]any{"key": fmt.Sprintf("z%d", i), "name": fmt.Sprintf("Z%d", i), "isActive": true})
			}
		},
		"duplicate keys": func(m map[string]any) {
			m["zones"] = append(m["zones"].([]any), map[string]any{"key": "dup", "name": "A", "isActive": true}, map[string]any{"key": "dup", "name": "B", "isActive": true})
		},
	}
	for name, edit := range edits {
		if _, err := ParseFloorConfigurationUpdate(setupBody(edit)); status(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// F03: graph-level validation against current state (400, never partial).
func TestF19PlanRejectsInvalidGraph(t *testing.T) {
	edits := map[string]func(m map[string]any){
		"omitted table":       func(m map[string]any) { m["tables"] = m["tables"].([]any)[:2] },
		"omitted zone":        func(m map[string]any) { m["zones"] = m["zones"].([]any)[1:] },
		"omitted connection":  func(m map[string]any) { m["connections"] = []any{} },
		"foreign table":       func(m map[string]any) { row(m, "tables", 0)["id"] = "00000000-0000-4000-8000-0000000000ff" },
		"duplicate table row": func(m map[string]any) { m["tables"] = append(m["tables"].([]any), row(m, "tables", 0)) },
		"duplicate code case": func(m map[string]any) { row(m, "tables", 1)["code"] = "t4" },
		"duplicate zone name": func(m map[string]any) { row(m, "zones", 0)["name"] = "terrace" },
		"unknown zone key":    func(m map[string]any) { row(m, "tables", 0)["zoneRef"] = map[string]any{"key": "nowhere"} },
		"self edge":           func(m map[string]any) { row(m, "connections", 0)["tableBRef"] = map[string]any{"id": tabT5} },
		"cross-zone edge":     func(m map[string]any) { row(m, "connections", 0)["tableBRef"] = map[string]any{"id": tabT7} },
		"wrong edge zone":     func(m map[string]any) { row(m, "connections", 0)["zoneRef"] = map[string]any{"id": zoneP} },
		"duplicate edge": func(m map[string]any) {
			m["connections"] = append(m["connections"].([]any), map[string]any{"zoneRef": map[string]any{"id": zoneT}, "tableARef": map[string]any{"id": tabT4}, "tableBRef": map[string]any{"id": tabT5}, "isActive": true})
		},
		"new unapproved edge": func(m map[string]any) {
			m["tables"] = append(m["tables"].([]any), map[string]any{"key": "t6", "zoneRef": map[string]any{"id": zoneT}, "code": "T6", "capacity": 2, "inService": true, "positionX": 80, "positionY": 50})
			m["connections"] = append(m["connections"].([]any), map[string]any{"zoneRef": map[string]any{"id": zoneT}, "tableARef": map[string]any{"id": tabT5}, "tableBRef": map[string]any{"key": "t6"}, "isActive": false})
		},
	}
	for name, edit := range edits {
		if _, err := plan(t, setupState(), setupBody(edit)); status(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// F02: request-local keys build the T4(6)+T5(4) pair on an empty floor; an
// isolated table is allowed and the response maps every key to a new ID.
func TestF19PlanCreatesKeyedLayout(t *testing.T) {
	body := []byte(`{"expectedLayoutVersion":1,"zones":[{"key":"terrace","name":"Terrace","isActive":true},{"key":"private","name":"Private","isActive":true}],
 "tables":[{"key":"t4","zoneRef":{"key":"terrace"},"code":"T4","capacity":6,"inService":true,"positionX":20,"positionY":50},
 {"key":"t5","zoneRef":{"key":"terrace"},"code":"T5","capacity":4,"inService":true,"positionX":50,"positionY":50},
 {"key":"t7","zoneRef":{"key":"private"},"code":"T7","capacity":8,"inService":true,"positionX":10,"positionY":10}],
 "connections":[{"zoneRef":{"key":"terrace"},"tableARef":{"key":"t5"},"tableBRef":{"key":"t4"},"isActive":true}]}`)
	p, err := plan(t, configurationState{}, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.newZones) != 2 || len(p.newTables) != 3 || len(p.newConnections) != 1 || len(p.created.Zones) != 2 || len(p.created.Tables) != 3 {
		t.Fatalf("plan %+v", p)
	}
	c := p.newConnections[0]
	if c.low >= c.high {
		t.Fatal("connection not canonical")
	}
	for _, table := range p.newTables {
		if *table.status != "AVAILABLE" {
			t.Fatalf("new in-service table status %s", *table.status)
		}
	}
}

func TestF19PlanNoOpAndPositionOnly(t *testing.T) {
	p, err := plan(t, setupState(), setupBody(nil))
	if err != nil || !p.empty() {
		t.Fatalf("unchanged layout must be a no-op: %+v %v", p, err)
	}
	busy := setupState()
	busy.tables[0].Busy, busy.tables[0].Status = true, "OCCUPIED"
	p, err = plan(t, busy, setupBody(func(m map[string]any) { row(m, "tables", 0)["positionX"] = 33.5 }))
	if err != nil || len(p.tableUpdates) != 1 || p.tableUpdates[0].status != nil {
		t.Fatalf("busy position-only edit must be allowed without status change: %+v %v", p, err)
	}
	p, err = plan(t, busy, setupBody(func(m map[string]any) { row(m, "zones", 1)["name"] = "Garden" }))
	if err != nil || len(p.zoneUpdates) != 1 {
		t.Fatalf("zone rename with busy member must be allowed: %v", err)
	}
}

// F04: busy tables reject capacity/code/zone/service/edge changes and zone disable.
func TestF19PlanBusyAndHistoryGuards(t *testing.T) {
	busy := setupState()
	busy.tables[0].Busy, busy.tables[0].Status = true, "HELD"
	edits := map[string]func(m map[string]any){
		"capacity": func(m map[string]any) { row(m, "tables", 0)["capacity"] = 5 },
		"code":     func(m map[string]any) { row(m, "tables", 0)["code"] = "T4A" },
		"out of service": func(m map[string]any) {
			row(m, "tables", 0)["inService"] = false
			row(m, "connections", 0)["isActive"] = false
		},
		"zone move":   func(m map[string]any) { row(m, "tables", 0)["zoneRef"] = map[string]any{"id": zoneP} },
		"retire edge": func(m map[string]any) { row(m, "connections", 0)["isActive"] = false },
		// Only the zone flag changes, so the zone rule (not a table rule) refuses it.
		"zone disable": func(m map[string]any) { row(m, "zones", 1)["isActive"] = false },
	}
	for name, edit := range edits {
		_, err := plan(t, busy, setupBody(edit))
		var ce ConfigError
		if !errors.As(err, &ce) || ce.Status != 409 || ce.Code != "TABLE_BUSY" {
			t.Errorf("%s: %v", name, err)
		}
	}
	locked := setupState()
	locked.tables[2].ZoneLocked = true // T7 has seating history
	_, err := plan(t, locked, setupBody(func(m map[string]any) { row(m, "tables", 2)["zoneRef"] = map[string]any{"id": zoneT} }))
	var ce ConfigError
	if !errors.As(err, &ce) || ce.Code != "HISTORY_PROTECTED" {
		t.Fatalf("history move: %v", err)
	}
	// An idle table without history may move; an idle table may retire with its edges.
	p, err := plan(t, setupState(), setupBody(func(m map[string]any) { row(m, "tables", 2)["zoneRef"] = map[string]any{"id": zoneT} }))
	if err != nil || len(p.tableUpdates) != 1 {
		t.Fatalf("idle move: %v", err)
	}
	p, err = plan(t, setupState(), setupBody(func(m map[string]any) {
		row(m, "tables", 0)["inService"] = false
		row(m, "connections", 0)["isActive"] = false
	}))
	if err != nil || len(p.tableUpdates) != 1 || *p.tableUpdates[0].status != "OUT_OF_SERVICE" || len(p.connectionUpdates) != 1 {
		t.Fatalf("retire: %+v %v", p, err)
	}
	// Codes may be swapped atomically within one edit.
	p, err = plan(t, setupState(), setupBody(func(m map[string]any) {
		row(m, "tables", 0)["code"] = "T5"
		row(m, "tables", 1)["code"] = "T4"
	}))
	if err != nil || len(p.tableUpdates) != 2 {
		t.Fatalf("swap: %v", err)
	}
}

func TestF19PauseAndArchivePlans(t *testing.T) {
	for _, edit := range []func(map[string]any){
		func(m map[string]any) { row(m, "zones", 1)["isActive"] = false },
		func(m map[string]any) { row(m, "tables", 0)["inService"] = false },
		func(m map[string]any) { row(m, "zones", 1)["archived"] = true },
		func(m map[string]any) { row(m, "tables", 0)["archived"] = true },
	} {
		p, err := plan(t, setupState(), setupBody(edit))
		if err != nil {
			t.Fatal(err)
		}
		if len(p.tableUpdates) == 0 {
			t.Fatal("pause/archive did not change table availability")
		}
		if len(p.connectionUpdates) != 0 {
			t.Fatal("pause/archive retired connection configuration")
		}
	}
	for _, field := range []string{"zones", "tables"} {
		_, err := ParseFloorConfigurationUpdate(setupBody(func(m map[string]any) { row(m, field, 0)["archived"] = "true" }))
		if status(err) != 400 {
			t.Fatal("nonboolean archived accepted")
		}
	}
}
