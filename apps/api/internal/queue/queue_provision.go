package queue

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

var ErrQueueConfiguration = errors.New("queue provisioning configuration conflicts or confirmation is invalid")

type QueueProvisionOptions struct {
	QueueID, RestaurantID, Name, Prefix, HostID, Database, Environment string
	ConfirmProduction                                                  bool
}

// ProvisionQueue is operator-only. The fixed UUID identifies a repeatable setup.
// A restaurant lock serializes prefix/name validation across concurrent operators.
func ProvisionQueue(ctx context.Context, db *gorm.DB, o QueueProvisionOptions) error {
	if !canonicalID(o.QueueID) || !canonicalID(o.RestaurantID) || !canonicalID(o.HostID) ||
		o.Name != strings.TrimSpace(o.Name) || o.Name == "" || len([]rune(o.Name)) > 120 ||
		!regexp.MustCompile(`^[A-Z]{1,3}$`).MatchString(o.Prefix) ||
		!activationDatabaseName.MatchString(o.Database) ||
		(o.Environment == "production" && !o.ConfirmProduction) {
		return ErrQueueConfiguration
	}
	o.QueueID = strings.ToLower(o.QueueID)
	o.RestaurantID = strings.ToLower(o.RestaurantID)
	o.HostID = strings.ToLower(o.HostID)
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var actual string
		if err := tx.Raw("SELECT current_database()").Scan(&actual).Error; err != nil {
			return err
		}
		if actual != o.Database {
			return ErrQueueConfiguration
		}
		var restaurants []string
		if err := tx.Raw("SELECT id FROM restaurants WHERE id=? FOR UPDATE", o.RestaurantID).Scan(&restaurants).Error; err != nil {
			return err
		}
		if len(restaurants) != 1 {
			return ErrNotFound
		}
		var hosts []string
		if err := tx.Raw("SELECT id FROM users WHERE id=? AND role='HOST' AND is_active FOR SHARE", o.HostID).Scan(&hosts).Error; err != nil {
			return err
		}
		if len(hosts) != 1 {
			return ErrQueueConfiguration
		}
		var existing []struct {
			RestaurantID, Name, TicketPrefix string
			IsActive                         bool
		}
		if err := tx.Raw("SELECT restaurant_id,name,ticket_prefix,is_active FROM service_queues WHERE id=? FOR UPDATE", o.QueueID).Scan(&existing).Error; err != nil {
			return err
		}
		if len(existing) > 0 {
			q := existing[0]
			if q.RestaurantID != o.RestaurantID || q.Name != o.Name || q.TicketPrefix != o.Prefix || !q.IsActive {
				return ErrQueueConfiguration
			}
		} else {
			var conflicts int64
			if err := tx.Raw("SELECT count(*) FROM service_queues WHERE restaurant_id=? AND (name=? OR ticket_prefix=?)", o.RestaurantID, o.Name, o.Prefix).Scan(&conflicts).Error; err != nil {
				return err
			}
			if conflicts > 0 {
				return ErrQueueConfiguration
			}
			if err := tx.Exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES (?,?,?,?)", o.QueueID, o.RestaurantID, o.Name, o.Prefix).Error; err != nil {
				return err
			}
		}
		return tx.Exec("INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES (?,?) ON CONFLICT DO NOTHING", o.HostID, o.QueueID).Error
	})
}
