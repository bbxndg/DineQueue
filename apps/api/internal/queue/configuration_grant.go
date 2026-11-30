package queue

import (
	"context"
	"errors"
	"strings"

	"dinequeue.local/api/internal/auth"
	"gorm.io/gorm"
)

// ErrConfigurationGrant is the fixed operator refusal; it carries no SQL or secrets.
var ErrConfigurationGrant = errors.New("configuration grant requires an existing restaurant, an active Host, the exact current database name and, in production, --i-understand-production")

type ConfigurationGrantOptions struct {
	RestaurantID, HostID, Database, Environment string
	ConfirmProduction, Revoke                   bool
}

type ConfigurationGrantResult struct {
	RestaurantID, RestaurantName, HostID string
	ActiveBefore, ActiveAfter            bool
}

// ProvisionConfigurationGrant is the only writer of restaurant_configuration_grants.
// It is operator-only (CLI), never reachable from HTTP, so no Host can grant itself
// or another Host. Granting or revoking twice is an idempotent no-op.
func ProvisionConfigurationGrant(ctx context.Context, db *gorm.DB, o ConfigurationGrantOptions) (ConfigurationGrantResult, error) {
	out := ConfigurationGrantResult{RestaurantID: strings.ToLower(o.RestaurantID), HostID: strings.ToLower(o.HostID)}
	if !canonicalID(o.RestaurantID) || !canonicalID(o.HostID) || !activationDatabaseName.MatchString(o.Database) ||
		(o.Environment == "production" && !o.ConfirmProduction) {
		return out, ErrConfigurationGrant
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var actual string
		if err := tx.Raw("SELECT current_database()").Scan(&actual).Error; err != nil {
			return err
		}
		if actual != o.Database {
			return ErrConfigurationGrant
		}
		var restaurants []string
		if err := tx.Raw("SELECT name FROM restaurants WHERE id=?", out.RestaurantID).Scan(&restaurants).Error; err != nil {
			return err
		}
		if len(restaurants) != 1 {
			return ErrConfigurationGrant
		}
		out.RestaurantName = restaurants[0]
		var current []bool
		if err := tx.Raw("SELECT is_active FROM restaurant_configuration_grants WHERE restaurant_id=? AND user_id=? FOR UPDATE", out.RestaurantID, out.HostID).Scan(&current).Error; err != nil {
			return err
		}
		out.ActiveBefore = len(current) == 1 && current[0]
		out.ActiveAfter = out.ActiveBefore
		if o.Revoke {
			if !out.ActiveBefore {
				return nil
			}
			out.ActiveAfter = false
			return checked(tx.Exec(`UPDATE restaurant_configuration_grants SET is_active=false,revoked_at=statement_timestamp(),updated_at=statement_timestamp()
 WHERE restaurant_id=? AND user_id=? AND is_active`, out.RestaurantID, out.HostID), 1)
		}
		var hosts []string
		if err := tx.Raw("SELECT id FROM users WHERE id=? AND role='HOST' AND is_active FOR SHARE", out.HostID).Scan(&hosts).Error; err != nil {
			return err
		}
		if len(hosts) != 1 {
			return ErrConfigurationGrant
		}
		if out.ActiveBefore {
			return nil
		}
		out.ActiveAfter = true
		if len(current) == 1 {
			return checked(tx.Exec(`UPDATE restaurant_configuration_grants SET is_active=true,revoked_at=NULL,updated_at=statement_timestamp()
 WHERE restaurant_id=? AND user_id=? AND NOT is_active`, out.RestaurantID, out.HostID), 1)
		}
		return tx.Exec("INSERT INTO restaurant_configuration_grants(restaurant_id,user_id) VALUES (?,?)", out.RestaurantID, out.HostID).Error
	})
	if err != nil {
		out.ActiveAfter = out.ActiveBefore
	}
	return out, err
}

// hasConfigurationGrant rechecks the explicit restaurant grant on the given handle.
// With lock=true it share-locks the grant row inside a write transaction so a
// concurrent operator revocation serializes with the change.
func (r *Repository) hasConfigurationGrant(ctx context.Context, user auth.User, restaurantID string, lock bool) (bool, error) {
	if user.Role != "HOST" {
		return false, nil
	}
	query := `SELECT g.restaurant_id FROM restaurant_configuration_grants g JOIN users u ON u.id=g.user_id
 WHERE g.restaurant_id=? AND g.user_id=? AND g.is_active AND u.role='HOST' AND u.is_active`
	if lock {
		query += " FOR SHARE OF g"
	}
	var rows []string
	err := r.db.WithContext(ctx).Raw(query, restaurantID, user.ID).Scan(&rows).Error
	return len(rows) == 1, err
}
