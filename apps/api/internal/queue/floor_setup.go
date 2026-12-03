package queue

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// F-19 / S3-AC-09 floor configuration contract (sprint3-ui-api-data.md §5).

const (
	maxConfigurationBody = 128 << 10
	maxConfigZones       = 20
	maxConfigTables      = 200
	maxConfigConnections = 1000
)

var (
	configurationKey = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	jsonInteger      = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	jsonNumber       = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// ConfigError is a client-facing configuration refusal with a fixed, safe message.
type ConfigError struct {
	Status        int
	Code, Message string
}

func (e ConfigError) Error() string { return e.Code + ": " + e.Message }

func invalidConfiguration(message string) error {
	return ConfigError{400, "VALIDATION_ERROR", message}
}

var (
	errStaleLayout = ConfigError{409, "STALE_LAYOUT", "The floor layout changed since you loaded it. Review the latest layout before saving or activating."}
	errTableBusy   = func(code string) error {
		return ConfigError{409, "TABLE_BUSY", "Table " + code + " is held, occupied or being turned over. Only its position can change until it is released."}
	}
	errZoneBusy = func(name string) error {
		return ConfigError{409, "TABLE_BUSY", "Zone " + name + " has a held, occupied or uncleaned table and cannot be deactivated yet."}
	}
	errHistoryProtected = func(code string) error {
		return ConfigError{409, "HISTORY_PROTECTED", "Table " + code + " has seating or connection history and cannot move to another zone. Retire it and add a new table instead."}
	}
)

// Response DTOs.
type ConfigZone struct {
	Archived bool   `json:"archived"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsActive bool   `json:"isActive"`
}
type ConfigTable struct {
	Archived   bool    `json:"archived"`
	ID         string  `json:"id"`
	ZoneID     string  `json:"zoneId"`
	Code       string  `json:"code"`
	Capacity   int     `json:"capacity"`
	Status     string  `json:"status"`
	InService  bool    `json:"inService"`
	Busy       bool    `json:"busy"`
	ZoneLocked bool    `json:"zoneLocked"`
	PositionX  float64 `json:"positionX"`
	PositionY  float64 `json:"positionY"`
	Version    int64   `json:"version"`
}
type ConfigConnection struct {
	ZoneID      string `json:"zoneId"`
	TableLowID  string `json:"tableLowId"`
	TableHighID string `json:"tableHighId"`
	IsActive    bool   `json:"isActive"`
}
type ConfigQueue struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	OperationsMode string `json:"operationsMode"`
	IsActive       bool   `json:"isActive"`
}
type CreatedKey struct {
	Key string `json:"key"`
	ID  string `json:"id"`
}
type CreatedKeys struct {
	Zones  []CreatedKey `json:"zones"`
	Tables []CreatedKey `json:"tables"`
}
type FloorConfiguration struct {
	RestaurantID   string             `json:"restaurantId"`
	RestaurantName string             `json:"restaurantName"`
	Timezone       string             `json:"timezone"`
	LayoutVersion  int64              `json:"layoutVersion"`
	Zones          []ConfigZone       `json:"zones"`
	Tables         []ConfigTable      `json:"tables"`
	Connections    []ConfigConnection `json:"connections"`
	// Queues lists only this restaurant's queues the caller already holds a queue grant for.
	Queues  []ConfigQueue `json:"queues"`
	Created *CreatedKeys  `json:"created,omitempty"`
}
type ConfigurableRestaurant struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

// Parsed write model. A reference names exactly one of an existing UUID or a
// request-local key for a new row of the same resource type.
type configRef struct{ id, key string }
type zoneWrite struct {
	archived      bool
	id, key, name string
	active        bool
}
type tableWrite struct {
	archived  bool
	id, key   string
	zone      configRef
	code      string
	capacity  int
	inService bool
	x, y      float64
}
type connectionWrite struct {
	zone, a, b configRef
	active     bool
}
type FloorConfigurationUpdate struct {
	ExpectedLayoutVersion int64
	zones                 []zoneWrite
	tables                []tableWrite
	connections           []connectionWrite
}

func jsonFields(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false
	}
	var out map[string]json.RawMessage
	return out, json.Unmarshal(raw, &out) == nil
}
func exactFields(m map[string]json.RawMessage, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}
func jsonString(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	var s string
	return s, len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &s) == nil
}
func jsonBool(raw json.RawMessage) (bool, bool) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}
func jsonInt(raw json.RawMessage) (int64, bool) {
	s := string(bytes.TrimSpace(raw))
	if !jsonInteger.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}
func jsonFloat(raw json.RawMessage) (float64, bool) {
	s := string(bytes.TrimSpace(raw))
	if !jsonNumber.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}
func jsonArray(raw json.RawMessage) ([]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	var out []json.RawMessage
	return out, json.Unmarshal(raw, &out) == nil
}

// cleanLabel trims a display label and rejects blank, overlong or control text.
func cleanLabel(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > max {
		return "", false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return value, true
}
func parseRef(raw json.RawMessage) (configRef, bool) {
	m, ok := jsonFields(raw)
	if !ok {
		return configRef{}, false
	}
	if exactFields(m, "id") {
		id, ok := jsonString(m["id"])
		if !ok || !canonicalID(id) {
			return configRef{}, false
		}
		return configRef{id: strings.ToLower(id)}, true
	}
	if exactFields(m, "key") {
		key, ok := jsonString(m["key"])
		return configRef{key: key}, ok && configurationKey.MatchString(key)
	}
	return configRef{}, false
}

// identity reads exactly one of id (existing) or key (new) plus the other fields.
func identity(m map[string]json.RawMessage, rest ...string) (id, key string, ok bool) {
	if _, hasID := m["id"]; hasID {
		if !exactFields(m, append([]string{"id"}, rest...)...) {
			return "", "", false
		}
		id, ok = jsonString(m["id"])
		if !ok || !canonicalID(id) {
			return "", "", false
		}
		return strings.ToLower(id), "", true
	}
	if !exactFields(m, append([]string{"key"}, rest...)...) {
		return "", "", false
	}
	key, ok = jsonString(m["key"])
	return "", key, ok && configurationKey.MatchString(key)
}

// ParseFloorConfigurationUpdate applies the exact PUT body contract. It rejects
// duplicate/unknown/missing fields, null, server-only fields (status/version),
// nonintegral numbers and out-of-range values before any database access.
func ParseFloorConfigurationUpdate(body []byte) (FloorConfigurationUpdate, error) {
	var out FloorConfigurationUpdate
	trimmed := bytes.TrimSpace(body)
	if len(body) > maxConfigurationBody {
		return out, invalidConfiguration("The layout request is larger than 128 KiB.")
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return out, invalidConfiguration("The layout request must be a JSON object.")
	}
	d := json.NewDecoder(bytes.NewReader(trimmed))
	if uniqueJSON(d) != nil {
		return out, invalidConfiguration("The layout request is malformed or repeats a field.")
	}
	if _, err := d.Token(); err != io.EOF {
		return out, invalidConfiguration("The layout request is malformed.")
	}
	top, ok := jsonFields(trimmed)
	if !ok || !exactFields(top, "expectedLayoutVersion", "zones", "tables", "connections") {
		return out, invalidConfiguration("Send exactly expectedLayoutVersion, zones, tables and connections.")
	}
	version, ok := jsonInt(top["expectedLayoutVersion"])
	if !ok || version < 1 {
		return out, invalidConfiguration("expectedLayoutVersion must be a positive whole number.")
	}
	out.ExpectedLayoutVersion = version
	zones, okZ := jsonArray(top["zones"])
	tables, okT := jsonArray(top["tables"])
	connections, okC := jsonArray(top["connections"])
	if !okZ || !okT || !okC {
		return out, invalidConfiguration("zones, tables and connections must be arrays.")
	}
	if len(zones) > maxConfigZones || len(tables) > maxConfigTables || len(connections) > maxConfigConnections {
		return out, invalidConfiguration("A restaurant may have at most 20 zones, 200 tables and 1000 connections.")
	}
	keys := map[string]bool{}
	for _, raw := range zones {
		m, ok := jsonFields(raw)
		if !ok {
			return out, invalidConfiguration("Each zone must be an object.")
		}
		archived := false
		if raw, exists := m["archived"]; exists {
			var valid bool
			archived, valid = jsonBool(raw)
			if !valid {
				return out, invalidConfiguration("archived must be true or false.")
			}
			delete(m, "archived")
		}
		id, key, ok := identity(m, "name", "isActive")
		if !ok {
			return out, invalidConfiguration("A zone is {id,name,isActive} or, when new, {key,name,isActive} with a lowercase key.")
		}
		rawName, okName := jsonString(m["name"])
		name, okLabel := cleanLabel(rawName, 100)
		active, okActive := jsonBool(m["isActive"])
		if !okName || !okLabel || !okActive {
			return out, invalidConfiguration("Zone names must be 1–100 visible characters and isActive must be true or false.")
		}
		if key != "" {
			if keys[key] {
				return out, invalidConfiguration("Request-local keys must be unique.")
			}
			keys[key] = true
		}
		out.zones = append(out.zones, zoneWrite{archived: archived, id: id, key: key, name: name, active: active})
	}
	for _, raw := range tables {
		m, ok := jsonFields(raw)
		if !ok {
			return out, invalidConfiguration("Each table must be an object.")
		}
		archived := false
		if raw, exists := m["archived"]; exists {
			var valid bool
			archived, valid = jsonBool(raw)
			if !valid {
				return out, invalidConfiguration("archived must be true or false.")
			}
			delete(m, "archived")
		}
		id, key, ok := identity(m, "zoneRef", "code", "capacity", "inService", "positionX", "positionY")
		if !ok {
			return out, invalidConfiguration("A table is {id or key, zoneRef, code, capacity, inService, positionX, positionY}; status and version are server-owned.")
		}
		zone, okZone := parseRef(m["zoneRef"])
		rawCode, okCode := jsonString(m["code"])
		code, okLabel := cleanLabel(rawCode, 20)
		capacity, okCapacity := jsonInt(m["capacity"])
		inService, okService := jsonBool(m["inService"])
		x, okX := jsonFloat(m["positionX"])
		y, okY := jsonFloat(m["positionY"])
		switch {
		case !okZone:
			return out, invalidConfiguration("zoneRef must be exactly {id} or {key}.")
		case !okCode || !okLabel:
			return out, invalidConfiguration("Table codes must be 1–20 visible characters.")
		case !okCapacity || capacity < 1 || capacity > 8:
			return out, invalidConfiguration("Table capacity must be a whole number from 1 to 8.")
		case !okService:
			return out, invalidConfiguration("inService must be true or false.")
		case !okX || !okY || x < 0 || x > 100 || y < 0 || y > 100:
			return out, invalidConfiguration("Table positions must be numbers from 0 to 100.")
		}
		if key != "" {
			if keys[key] {
				return out, invalidConfiguration("Request-local keys must be unique.")
			}
			keys[key] = true
		}
		out.tables = append(out.tables, tableWrite{archived: archived, id: id, key: key, zone: zone, code: code, capacity: int(capacity), inService: inService, x: x, y: y})
	}
	for _, raw := range connections {
		m, ok := jsonFields(raw)
		if !ok || !exactFields(m, "zoneRef", "tableARef", "tableBRef", "isActive") {
			return out, invalidConfiguration("A connection is exactly {zoneRef, tableARef, tableBRef, isActive}.")
		}
		zone, okZone := parseRef(m["zoneRef"])
		a, okA := parseRef(m["tableARef"])
		b, okB := parseRef(m["tableBRef"])
		active, okActive := jsonBool(m["isActive"])
		if !okZone || !okA || !okB || !okActive {
			return out, invalidConfiguration("Connection references must be exactly {id} or {key} and isActive true or false.")
		}
		out.connections = append(out.connections, connectionWrite{zone: zone, a: a, b: b, active: active})
	}
	return out, nil
}

// configurationState is the locked current inventory read from the database.
type configurationState struct {
	zones       []ConfigZone
	tables      []ConfigTable
	connections []ConfigConnection
}

type plannedZone struct {
	archived      bool
	id, key, name string
	active        bool
}
type plannedTable struct {
	archived, inService   bool
	id, key, zoneID, code string
	capacity              int
	x, y                  float64
	status                *string // nil keeps the current operational status
}
type plannedConnection struct {
	zoneID, low, high string
	active            bool
}
type configurationPlan struct {
	newZones, zoneUpdates             []plannedZone
	newTables, tableUpdates           []plannedTable
	newConnections, connectionUpdates []plannedConnection
	created                           CreatedKeys
}

func (p configurationPlan) empty() bool {
	return len(p.newZones)+len(p.zoneUpdates)+len(p.newTables)+len(p.tableUpdates)+len(p.newConnections)+len(p.connectionUpdates) == 0
}
func (p configurationPlan) summary() map[string]int {
	return map[string]int{"zonesCreated": len(p.newZones), "zonesUpdated": len(p.zoneUpdates), "tablesCreated": len(p.newTables),
		"tablesUpdated": len(p.tableUpdates), "connectionsCreated": len(p.newConnections), "connectionsUpdated": len(p.connectionUpdates)}
}

func pairKey(a, b string) (string, string) {
	if a > b {
		return b, a
	}
	return a, b
}

// planConfiguration validates the complete final graph against the locked current
// state and returns only the field changes. It is pure so validation can be unit
// tested; newID supplies server-generated identities.
func planConfiguration(state configurationState, update FloorConfigurationUpdate, newID func() string) (configurationPlan, error) {
	plan := configurationPlan{created: CreatedKeys{Zones: []CreatedKey{}, Tables: []CreatedKey{}}}
	currentZones := map[string]ConfigZone{}
	for _, z := range state.zones {
		currentZones[z.ID] = z
	}
	currentTables := map[string]ConfigTable{}
	for _, t := range state.tables {
		currentTables[t.ID] = t
	}
	currentEdges := map[[2]string]ConfigConnection{}
	for _, c := range state.connections {
		currentEdges[[2]string{c.TableLowID, c.TableHighID}] = c
	}

	// 1. Zones: every existing row exactly once; new rows get server IDs.
	finalZones := map[string]plannedZone{} // by final ID
	zoneByKey := map[string]string{}
	seenZones := map[string]bool{}
	zoneNames := map[string]bool{}
	for _, z := range update.zones {
		final := plannedZone{archived: z.archived, id: z.id, key: z.key, name: z.name, active: z.active}
		if z.id != "" {
			if _, ok := currentZones[z.id]; !ok {
				return plan, invalidConfiguration("A submitted zone does not belong to this restaurant.")
			}
			if seenZones[z.id] {
				return plan, invalidConfiguration("A zone appears more than once.")
			}
			seenZones[z.id] = true
		} else {
			final.id = newID()
			zoneByKey[z.key] = final.id
		}
		folded := strings.ToLower(z.name)
		if zoneNames[folded] {
			return plan, invalidConfiguration("Zone names must be unique (ignoring letter case).")
		}
		zoneNames[folded] = true
		finalZones[final.id] = final
	}
	if len(seenZones) != len(currentZones) {
		return plan, invalidConfiguration("Submit every existing zone. Deactivate a zone instead of omitting it.")
	}
	resolveZone := func(ref configRef) (string, bool) {
		if ref.id != "" {
			_, ok := currentZones[ref.id]
			return ref.id, ok
		}
		id, ok := zoneByKey[ref.key]
		return id, ok
	}

	// 2. Tables.
	type finalTable struct {
		plannedTable
		existing bool
		current  ConfigTable
	}
	finalTables := map[string]finalTable{}
	tableByKey := map[string]string{}
	seenTables := map[string]bool{}
	codes := map[string]bool{}
	order := []string{}
	for _, t := range update.tables {
		zoneID, ok := resolveZone(t.zone)
		if !ok {
			return plan, invalidConfiguration("A table refers to a zone that is not in this request.")
		}
		final := finalTable{plannedTable: plannedTable{archived: t.archived, inService: t.inService, id: t.id, key: t.key, zoneID: zoneID, code: t.code, capacity: t.capacity, x: t.x, y: t.y}}
		if t.id != "" {
			current, ok := currentTables[t.id]
			if !ok {
				return plan, invalidConfiguration("A submitted table does not belong to this restaurant.")
			}
			if seenTables[t.id] {
				return plan, invalidConfiguration("A table appears more than once.")
			}
			seenTables[t.id] = true
			final.existing, final.current = true, current
		} else {
			final.id = newID()
			tableByKey[t.key] = final.id
		}
		folded := strings.ToLower(t.code)
		if codes[folded] {
			return plan, invalidConfiguration("Table codes must be unique (ignoring letter case), including retired tables.")
		}
		codes[folded] = true
		finalTables[final.id] = final
		order = append(order, final.id)
	}
	if len(seenTables) != len(currentTables) {
		return plan, invalidConfiguration("Submit every existing table. Take a table out of service instead of omitting it.")
	}
	resolveTable := func(ref configRef) (string, bool) {
		if ref.id != "" {
			_, ok := currentTables[ref.id]
			return ref.id, ok
		}
		id, ok := tableByKey[ref.key]
		return id, ok
	}

	// 3. Connections: canonical pairs, explicit approval only.
	type finalEdge struct {
		plannedConnection
		existing bool
	}
	finalEdges := map[[2]string]finalEdge{}
	edgeOrder := [][2]string{}
	for _, c := range update.connections {
		zoneID, okZ := resolveZone(c.zone)
		a, okA := resolveTable(c.a)
		b, okB := resolveTable(c.b)
		if !okZ || !okA || !okB {
			return plan, invalidConfiguration("A connection refers to a zone or table that is not in this request.")
		}
		if a == b {
			return plan, invalidConfiguration("A table cannot be connected to itself.")
		}
		low, high := pairKey(a, b)
		pair := [2]string{low, high}
		if _, dup := finalEdges[pair]; dup {
			return plan, invalidConfiguration("A connection appears more than once.")
		}
		_, existing := currentEdges[pair]
		if !existing && !c.active {
			return plan, invalidConfiguration("A new connection must be approved (isActive true).")
		}
		finalEdges[pair] = finalEdge{plannedConnection{zoneID: zoneID, low: low, high: high, active: c.active}, existing}
		edgeOrder = append(edgeOrder, pair)
	}
	for pair := range currentEdges {
		if !finalEdges[pair].existing {
			return plan, invalidConfiguration("Submit every existing connection. Set isActive false to retire one.")
		}
	}

	// 4. Busy and historical protection (409) against the locked database state.
	busy := func(id string) bool { t, ok := finalTables[id]; return ok && t.existing && t.current.Busy }
	for _, id := range order {
		t := finalTables[id]
		if !t.existing {
			continue
		}
		c := t.current
		core := t.zoneID != c.ZoneID || t.code != c.Code || t.capacity != c.Capacity || t.inService != c.InService || t.archived != c.Archived || !(finalZones[t.zoneID].active && !finalZones[t.zoneID].archived)
		if c.Busy && core {
			return plan, errTableBusy(c.Code)
		}
		if t.zoneID != c.ZoneID && c.ZoneLocked {
			return plan, errHistoryProtected(c.Code)
		}
	}
	for _, pair := range edgeOrder {
		e := finalEdges[pair]
		changed := !e.existing || currentEdges[pair].IsActive != e.active
		if changed && (busy(e.low) || busy(e.high)) {
			code := finalTables[e.low].current.Code
			if !busy(e.low) {
				code = finalTables[e.high].current.Code
			}
			return plan, errTableBusy(code)
		}
	}
	for _, z := range update.zones {
		if z.id == "" || (z.active && !z.archived) || (!currentZones[z.id].IsActive || currentZones[z.id].Archived) {
			continue
		}
		for _, t := range state.tables {
			if t.ZoneID == z.id && t.Busy {
				return plan, errZoneBusy(currentZones[z.id].Name)
			}
		}
	}

	// 5. Final graph consistency.
	for _, pair := range edgeOrder {
		e := finalEdges[pair]
		if finalTables[e.low].zoneID != e.zoneID || finalTables[e.high].zoneID != e.zoneID {
			return plan, invalidConfiguration("Both connected tables must be in the connection's zone (" + finalTables[e.low].code + " + " + finalTables[e.high].code + ").")
		}
		if e.active && (!e.existing || !currentEdges[pair].IsActive) && (!finalZones[e.zoneID].active || finalZones[e.zoneID].archived || !finalTables[e.low].inService || finalTables[e.low].archived || !finalTables[e.high].inService || finalTables[e.high].archived) {
			return plan, invalidConfiguration("An approved connection needs two in-service tables in an active zone (" + finalTables[e.low].code + " + " + finalTables[e.high].code + ").")
		}
	}

	// 6. Changes only.
	for _, z := range update.zones {
		if z.id == "" {
			id := zoneByKey[z.key]
			plan.newZones = append(plan.newZones, finalZones[id])
			plan.created.Zones = append(plan.created.Zones, CreatedKey{Key: z.key, ID: id})
			continue
		}
		if current := currentZones[z.id]; current.Name != z.name || current.IsActive != z.active || current.Archived != z.archived {
			plan.zoneUpdates = append(plan.zoneUpdates, finalZones[z.id])
		}
	}
	status := func(inService bool) *string {
		s := "OUT_OF_SERVICE"
		if inService {
			s = "AVAILABLE"
		}
		return &s
	}
	for _, id := range order {
		t := finalTables[id]
		if !t.existing {
			t.status = status(t.inService && !t.archived && finalZones[t.zoneID].active && !finalZones[t.zoneID].archived)
			plan.newTables = append(plan.newTables, t.plannedTable)
			plan.created.Tables = append(plan.created.Tables, CreatedKey{Key: t.key, ID: id})
			continue
		}
		c := t.current
		effective := t.inService && !t.archived && finalZones[t.zoneID].active && !finalZones[t.zoneID].archived
		if !c.Busy && effective != (c.Status != "OUT_OF_SERVICE") {
			t.status = status(t.inService && !t.archived && finalZones[t.zoneID].active && !finalZones[t.zoneID].archived)
		}
		if t.archived != c.Archived || t.inService != c.InService || t.status != nil || t.zoneID != c.ZoneID || t.code != c.Code || t.capacity != c.Capacity || t.x != c.PositionX || t.y != c.PositionY {
			plan.tableUpdates = append(plan.tableUpdates, t.plannedTable)
		}
	}
	for _, pair := range edgeOrder {
		e := finalEdges[pair]
		if !e.existing {
			plan.newConnections = append(plan.newConnections, e.plannedConnection)
		} else if currentEdges[pair].IsActive != e.active {
			plan.connectionUpdates = append(plan.connectionUpdates, e.plannedConnection)
		}
	}
	sort.Slice(plan.tableUpdates, func(i, j int) bool { return plan.tableUpdates[i].id < plan.tableUpdates[j].id })
	return plan, nil
}
