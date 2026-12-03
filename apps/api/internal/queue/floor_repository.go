package queue

import (
	"context"

	"dinequeue.local/api/internal/auth"
)

func (r *Repository) floorSnapshot(ctx context.Context, queueID string) (FloorSnapshot, error) {
	snapshot := FloorSnapshot{Zones: []FloorZone{}, Assignments: []Assignment{}}
	result := r.db.WithContext(ctx).Raw(`SELECT q.id AS queue_id,q.restaurant_id,q.operations_mode,q.hold_ttl_seconds,
 COALESCE(f.layout_version,1) AS layout_version,transaction_timestamp() AS server_now
 FROM service_queues q LEFT JOIN restaurant_floor_state f ON f.restaurant_id=q.restaurant_id WHERE q.id=?`, queueID).Scan(&snapshot)
	if result.Error != nil {
		return snapshot, result.Error
	}
	if result.RowsAffected != 1 {
		return snapshot, auth.ErrForbidden
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT id,name,is_active FROM floor_zones WHERE restaurant_id=? AND NOT archived ORDER BY id`, snapshot.RestaurantID).Scan(&snapshot.Zones).Error; err != nil {
		return snapshot, err
	}
	var tables []struct {
		FloorTable
		ZoneID string
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT id,zone_id,code,capacity,status,position_x,position_y,version FROM dining_tables WHERE restaurant_id=? AND NOT archived ORDER BY code,id`, snapshot.RestaurantID).Scan(&tables).Error; err != nil {
		return snapshot, err
	}
	var edges []struct{ ZoneID, TableLowID, TableHighID string }
	if err := r.db.WithContext(ctx).Raw(`SELECT zone_id,table_low_id,table_high_id FROM table_connections WHERE restaurant_id=? AND is_active AND table_low_id IN (SELECT id FROM dining_tables WHERE NOT archived) AND table_high_id IN (SELECT id FROM dining_tables WHERE NOT archived) ORDER BY table_low_id,table_high_id`, snapshot.RestaurantID).Scan(&edges).Error; err != nil {
		return snapshot, err
	}
	tablesByZone := make(map[string][]FloorTable, len(snapshot.Zones))
	connectionsByZone := make(map[string][]FloorConnection, len(snapshot.Zones))
	for _, zone := range snapshot.Zones {
		tablesByZone[zone.ID] = []FloorTable{}
		connectionsByZone[zone.ID] = []FloorConnection{}
	}
	// Append in query order so grouping preserves the public response ordering.
	for _, table := range tables {
		tablesByZone[table.ZoneID] = append(tablesByZone[table.ZoneID], table.FloorTable)
	}
	for _, edge := range edges {
		connectionsByZone[edge.ZoneID] = append(connectionsByZone[edge.ZoneID], FloorConnection{[2]string{edge.TableLowID, edge.TableHighID}})
	}
	for i := range snapshot.Zones {
		zone := &snapshot.Zones[i]
		zone.Tables = tablesByZone[zone.ID]
		zone.Connections = connectionsByZone[zone.ID]
	}
	snapshot.ServerNow = snapshot.ServerNow.UTC()
	if snapshot.Zones == nil {
		snapshot.Zones = []FloorZone{}
	}
	snapshot.Assignments = []Assignment{}
	var assignmentIDs []string
	if err := r.db.Raw("SELECT id FROM seating_assignments WHERE queue_id=? AND (status IN ('HELD','ACTIVE') OR (status='CLOSED' AND turnover_phase<>'CLEANED')) ORDER BY held_at,id", queueID).Scan(&assignmentIDs).Error; err != nil {
		return snapshot, err
	}
	for _, id := range assignmentIDs {
		a, err := r.assignment(queueID, id)
		if err != nil {
			return snapshot, err
		}
		snapshot.Assignments = append(snapshot.Assignments, a)
	}
	return snapshot, nil
}
