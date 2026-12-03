package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"dinequeue.local/api/internal/auth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ConfigurableRestaurants lists restaurants the Host holds an explicit active
// configuration grant for. A queue grant alone never appears here.
func (s *Service) ConfigurableRestaurants(ctx context.Context, user auth.User) ([]ConfigurableRestaurant, error) {
	if user.Role != "HOST" {
		return nil, auth.ErrForbidden
	}
	out := []ConfigurableRestaurant{}
	err := s.repository.db.WithContext(ctx).Raw(`SELECT r.id,r.name,r.timezone FROM restaurant_configuration_grants g
 JOIN restaurants r ON r.id=g.restaurant_id JOIN users u ON u.id=g.user_id
 WHERE g.user_id=? AND g.is_active AND u.role='HOST' AND u.is_active ORDER BY r.name,r.id`, user.ID).Scan(&out).Error
	return out, err
}

func (s *Service) configurationScope(ctx context.Context, user auth.User, restaurantID string) (string, error) {
	if user.Role != "HOST" {
		return "", auth.ErrForbidden
	}
	if !canonicalID(restaurantID) {
		return "", ErrNotFound
	}
	restaurantID = strings.ToLower(restaurantID)
	granted, err := s.repository.hasConfigurationGrant(ctx, user, restaurantID, false)
	if err != nil {
		return "", err
	}
	if !granted {
		// Unknown and ungranted restaurants are indistinguishable.
		return "", auth.ErrForbidden
	}
	return restaurantID, nil
}

// FloorConfiguration is a read-only repeatable-read view for a configuration-granted Host.
func (s *Service) FloorConfiguration(ctx context.Context, user auth.User, restaurantID string) (FloorConfiguration, error) {
	var out FloorConfiguration
	restaurantID, err := s.configurationScope(ctx, user, restaurantID)
	if err != nil {
		return out, err
	}
	err = s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		granted, err := r.hasConfigurationGrant(ctx, user, restaurantID, false)
		if err != nil {
			return err
		}
		if !granted {
			return auth.ErrForbidden
		}
		out, err = r.floorConfiguration(ctx, user, restaurantID)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}

func (r *Repository) configurationState(ctx context.Context, restaurantID string) (configurationState, error) {
	state := configurationState{zones: []ConfigZone{}, tables: []ConfigTable{}, connections: []ConfigConnection{}}
	db := r.db.WithContext(ctx)
	if err := db.Raw("SELECT id,name,is_active,archived FROM floor_zones WHERE restaurant_id=? ORDER BY name,id", restaurantID).Scan(&state.zones).Error; err != nil {
		return state, err
	}
	// Busy = live operational state or an unreleased member claim. ZoneLocked = any
	// historical membership or connection row references the (restaurant,zone,table) key.
	if err := db.Raw(`SELECT t.id,t.zone_id,t.code,t.capacity,t.status,COALESCE(t.configured_in_service,t.status<>'OUT_OF_SERVICE') AS in_service,t.archived,
 (t.status IN ('HELD','OCCUPIED','DIRTY','CLEANING') OR EXISTS(SELECT 1 FROM seating_assignment_tables m WHERE m.table_id=t.id AND m.released_at IS NULL)) AS busy,
 (EXISTS(SELECT 1 FROM seating_assignment_tables m WHERE m.table_id=t.id) OR EXISTS(SELECT 1 FROM table_connections c WHERE c.table_low_id=t.id OR c.table_high_id=t.id)) AS zone_locked,
 t.position_x,t.position_y,t.version FROM dining_tables t WHERE t.restaurant_id=? ORDER BY t.code,t.id`, restaurantID).Scan(&state.tables).Error; err != nil {
		return state, err
	}
	err := db.Raw("SELECT zone_id,table_low_id,table_high_id,is_active FROM table_connections WHERE restaurant_id=? ORDER BY table_low_id,table_high_id", restaurantID).Scan(&state.connections).Error
	return state, err
}

func (r *Repository) floorConfiguration(ctx context.Context, user auth.User, restaurantID string) (FloorConfiguration, error) {
	out := FloorConfiguration{RestaurantID: restaurantID, Queues: []ConfigQueue{}}
	var meta []struct {
		Name, Timezone string
		LayoutVersion  int64
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT r.name,r.timezone,COALESCE(f.layout_version,1) AS layout_version
 FROM restaurants r LEFT JOIN restaurant_floor_state f ON f.restaurant_id=r.id WHERE r.id=?`, restaurantID).Scan(&meta).Error; err != nil {
		return out, err
	}
	if len(meta) != 1 {
		return out, auth.ErrForbidden
	}
	out.RestaurantName, out.Timezone, out.LayoutVersion = meta[0].Name, meta[0].Timezone, meta[0].LayoutVersion
	state, err := r.configurationState(ctx, restaurantID)
	if err != nil {
		return out, err
	}
	out.Zones, out.Tables, out.Connections = state.zones, state.tables, state.connections
	err = r.db.WithContext(ctx).Raw(`SELECT q.id,q.name,q.operations_mode,q.is_active FROM service_queues q
 JOIN operator_queue_permissions p ON p.queue_id=q.id AND p.user_id=? WHERE q.restaurant_id=? ORDER BY q.name,q.id`, user.ID, restaurantID).Scan(&out.Queues).Error
	return out, err
}

func (r *Repository) audit(restaurantID, actorID, action string, version int64, queueID *string, changes any) error {
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	return r.db.Exec(`INSERT INTO floor_configuration_audit(id,restaurant_id,actor_id,action,layout_version,queue_id,changes)
 VALUES (?,?,?,?,?,?,?::jsonb)`, uuid.NewString(), restaurantID, actorID, action, version, queueID, string(data)).Error
}

// UpdateFloorConfiguration applies one atomic, versioned layout edit. Lock order
// follows the seating coordinator: floor -> tables in UUID order. Seating, expiry
// and turnover paths all take the floor lock first, so busy state read here is
// stable. Any validation, update, audit or snapshot failure rolls back everything.
func (s *Service) UpdateFloorConfiguration(ctx context.Context, user auth.User, restaurantID string, update FloorConfigurationUpdate) (FloorConfiguration, error) {
	var out FloorConfiguration
	restaurantID, err := s.configurationScope(ctx, user, restaurantID)
	if err != nil {
		return out, err
	}
	err = s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		if granted, err := r.hasConfigurationGrant(ctx, user, restaurantID, false); err != nil || !granted {
			if err == nil {
				err = auth.ErrForbidden
			}
			return err
		}
		if err := tx.Exec("INSERT INTO restaurant_floor_state(restaurant_id) VALUES (?) ON CONFLICT DO NOTHING", restaurantID).Error; err != nil {
			return err
		}
		var version int64
		if err := tx.Raw("SELECT layout_version FROM restaurant_floor_state WHERE restaurant_id=? FOR UPDATE", restaurantID).Scan(&version).Error; err != nil {
			return err
		}
		// Recheck under the floor lock so a concurrent revocation is serialized.
		if granted, err := r.hasConfigurationGrant(ctx, user, restaurantID, true); err != nil || !granted {
			if err == nil {
				err = auth.ErrForbidden
			}
			return err
		}
		if version != update.ExpectedLayoutVersion {
			return errStaleLayout
		}
		var locked []string
		if err := tx.Raw("SELECT id FROM dining_tables WHERE restaurant_id=? ORDER BY id FOR UPDATE", restaurantID).Scan(&locked).Error; err != nil {
			return err
		}
		state, err := r.configurationState(ctx, restaurantID)
		if err != nil {
			return err
		}
		plan, err := planConfiguration(state, update, uuid.NewString)
		if err != nil {
			return err
		}
		if !plan.empty() {
			if err := r.applyConfiguration(restaurantID, user.ID, plan); err != nil {
				return err
			}
			if err := tx.Raw("UPDATE restaurant_floor_state SET layout_version=layout_version+1 WHERE restaurant_id=? RETURNING layout_version", restaurantID).Scan(&version).Error; err != nil {
				return err
			}
			if err := r.audit(restaurantID, user.ID, "UPDATE_LAYOUT", version, nil, plan.summary()); err != nil {
				return err
			}
			if err := RecordFloorConfigurationSnapshot(ctx, tx, restaurantID); err != nil {
				return err
			}
		}
		out, err = r.floorConfiguration(ctx, user, restaurantID)
		if err != nil {
			return err
		}
		created := plan.created
		out.Created = &created
		return nil
	})
	return out, err
}

func (r *Repository) applyConfiguration(restaurantID, actorID string, plan configurationPlan) error {
	tx := r.db
	// Names/codes may be swapped within one edit; uniqueness is checked at commit.
	if err := tx.Exec("SET CONSTRAINTS floor_zones_restaurant_id_name_key, dining_tables_restaurant_id_code_key DEFERRED").Error; err != nil {
		return err
	}
	for _, z := range plan.newZones {
		if err := tx.Exec("INSERT INTO floor_zones(id,restaurant_id,name,is_active,archived) VALUES (?,?,?,?,?)", z.id, restaurantID, z.name, z.active, z.archived).Error; err != nil {
			return err
		}
	}
	for _, z := range plan.zoneUpdates {
		if err := checked(tx.Exec("UPDATE floor_zones SET name=?,is_active=?,archived=? WHERE id=? AND restaurant_id=?", z.name, z.active, z.archived, z.id, restaurantID), 1); err != nil {
			return err
		}
	}
	for _, t := range plan.newTables {
		if err := tx.Exec(`INSERT INTO dining_tables(id,restaurant_id,zone_id,code,capacity,status,position_x,position_y,archived,configured_in_service)
 VALUES (?,?,?,?,?,?,?,?,?,?)`, t.id, restaurantID, t.zoneID, t.code, t.capacity, *t.status, t.x, t.y, t.archived, t.inService).Error; err != nil {
			return err
		}
	}
	for _, t := range plan.tableUpdates {
		// A status change is only ever AVAILABLE<->OUT_OF_SERVICE on an idle table;
		// the guard makes a concurrent operational change a stale conflict.
		var status any
		if t.status != nil {
			status = *t.status
		}
		if err := checked(tx.Exec(`UPDATE dining_tables SET zone_id=?,code=?,capacity=?,position_x=?,position_y=?,
 archived=?,configured_in_service=?,status=COALESCE(?::text,status),version=version+1,updated_at=statement_timestamp()
 WHERE id=? AND restaurant_id=? AND (?::text IS NULL OR status IN ('AVAILABLE','OUT_OF_SERVICE'))`,
			t.zoneID, t.code, t.capacity, t.x, t.y, t.archived, t.inService, status, t.id, restaurantID, status), 1); err != nil {
			return err
		}
	}
	for _, c := range plan.newConnections {
		if err := tx.Exec(`INSERT INTO table_connections(restaurant_id,zone_id,table_low_id,table_high_id,is_active,approved_by)
 VALUES (?,?,?,?,true,?)`, restaurantID, c.zoneID, c.low, c.high, actorID).Error; err != nil {
			return err
		}
	}
	for _, c := range plan.connectionUpdates {
		if err := checked(tx.Exec(`UPDATE table_connections SET is_active=?,approved_by=CASE WHEN ? THEN ?::uuid ELSE approved_by END
 WHERE restaurant_id=? AND table_low_id=? AND table_high_id=?`, c.active, c.active, actorID, restaurantID, c.low, c.high), 1); err != nil {
			return err
		}
	}
	return nil
}

type EnableSeatingRequest struct {
	ExpectedLayoutVersion int64  `json:"expectedLayoutVersion"`
	IdempotencyKey        string `json:"idempotencyKey"`
}
type SeatingActivation struct {
	QueueID        string `json:"queueId"`
	OperationsMode string `json:"operationsMode"`
	LayoutVersion  int64  `json:"layoutVersion"`
}

var (
	errActivationFloorNotReady = ConfigError{409, "FLOOR_NOT_READY", "Add at least one table in an active zone and save the layout before enabling seating."}
	errActivationCalled        = ConfigError{409, "CALL_IN_PROGRESS", "Complete or resolve the currently called ticket before enabling seating."}
)

// ActivateSeating is the separate, explicit web activation (never part of a
// layout save). It needs the queue grant and the restaurant configuration grant,
// replays an identical successful action before version validation, treats an
// already-SEATING queue as an authorized no-op and otherwise reuses the CLI rules.
func (s *Service) ActivateSeating(ctx context.Context, u auth.User, q string, request EnableSeatingRequest) (SeatingActivation, error) {
	var out SeatingActivation
	if err := authorizeHost(ctx, s.repository, u, q); err != nil {
		return out, err
	}
	q = strings.ToLower(q)
	if !canonicalID(request.IdempotencyKey) || request.ExpectedLayoutVersion < 1 {
		return out, ErrValidation
	}
	request.IdempotencyKey = strings.ToLower(request.IdempotencyKey)
	var restaurant string
	if err := s.repository.db.WithContext(ctx).Raw("SELECT restaurant_id FROM service_queues WHERE id=?", q).Scan(&restaurant).Error; err != nil {
		return out, err
	}
	if granted, err := s.repository.hasConfigurationGrant(ctx, u, restaurant, false); err != nil || !granted {
		if err == nil {
			err = auth.ErrForbidden
		}
		return out, err
	}
	const op = "enable-seating"
	hash := actionHash(op, request)
	if found, err := s.repository.replay(u, q, op, request.IdempotencyKey, hash, &out); err != nil || found {
		return out, err
	}
	err := s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		if err := r.lockFloorQueue(ctx, u, q); err != nil {
			var me matchError
			if errors.As(err, &me) && me == "SEATING_NOT_ENABLED" {
				return errActivationFloorNotReady
			}
			return err
		}
		if granted, err := r.hasConfigurationGrant(ctx, u, restaurant, true); err != nil || !granted {
			if err == nil {
				err = auth.ErrForbidden
			}
			return err
		}
		if found, err := r.replay(u, q, op, request.IdempotencyKey, hash, &out); err != nil || found {
			return err
		}
		var current struct {
			OperationsMode string
			LayoutVersion  int64
		}
		if err := tx.Raw(`SELECT q.operations_mode,f.layout_version FROM service_queues q JOIN restaurant_floor_state f ON f.restaurant_id=q.restaurant_id
 WHERE q.id=?`, q).Scan(&current).Error; err != nil {
			return err
		}
		at := s.now().UTC().Truncate(time.Microsecond)
		out = SeatingActivation{QueueID: q, OperationsMode: "SEATING", LayoutVersion: current.LayoutVersion}
		if current.OperationsMode == "SEATING" {
			return r.record(u, q, op, request.IdempotencyKey, hash, out, at)
		}
		if current.LayoutVersion != request.ExpectedLayoutVersion {
			return errStaleLayout
		}
		switch err := activateLockedQueue(tx, restaurant, q); {
		case errors.Is(err, ErrActivationFloor):
			return errActivationFloorNotReady
		case errors.Is(err, ErrActivationLegacyCalled):
			return errActivationCalled
		case err != nil:
			return err
		}
		if err := r.audit(restaurant, u.ID, "ENABLE_SEATING", current.LayoutVersion, &q, map[string]string{"modeBefore": "MANUAL", "modeAfter": "SEATING"}); err != nil {
			return err
		}
		return r.record(u, q, op, request.IdempotencyKey, hash, out, at)
	})
	if err != nil {
		out = SeatingActivation{}
	}
	return out, err
}
