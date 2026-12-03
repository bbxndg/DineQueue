package queue

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RecordFloorConfigurationSnapshot must run in the configuration write transaction
// after the complete change under the floor lock. Future floor edits reuse it.
func RecordFloorConfigurationSnapshot(ctx context.Context, tx *gorm.DB, restaurantID string) error {
	result := tx.WithContext(ctx).Exec(`INSERT INTO floor_configuration_snapshots(id,restaurant_id,effective_at,layout_version,tables)
 SELECT ?,f.restaurant_id,statement_timestamp(),f.layout_version,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('tableId',t.id,'zoneId',t.zone_id,
 'code',t.code,'capacity',t.capacity,'inService',z.is_active AND t.status<>'OUT_OF_SERVICE') ORDER BY t.id)
 FROM dining_tables t JOIN floor_zones z ON z.id=t.zone_id AND z.restaurant_id=t.restaurant_id
 WHERE t.restaurant_id=f.restaurant_id),'[]'::jsonb)
 FROM restaurant_floor_state f WHERE f.restaurant_id=?`, uuid.NewString(), restaurantID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrFloorConfiguration
	}
	return nil
}
