//go:build integration

package queue

import (
	"context"
	"testing"

	"dinequeue.local/api/internal/auth"
	"github.com/google/uuid"
)

func TestS3ConcurrentQueueProvision(t *testing.T) {
	for _, identical := range []bool{true, false} {
		name := "conflicting prefix"
		if identical {
			name = "identical setup"
		}
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			ctx := context.Background()
			ticket, err := f.service.Join(ctx, auth.User{ID: customer1, Role: "CUSTOMER"}, auth.DemoQueueID, 3)
			if err != nil {
				t.Fatal(err)
			}
			var database, before string
			if err := f.db.Raw("SELECT current_database()").Scan(&database).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Raw("SELECT row_to_json(e)::text FROM queue_entries e WHERE id=?", ticket.ID).Scan(&before).Error; err != nil {
				t.Fatal(err)
			}
			o := QueueProvisionOptions{QueueID: uuid.NewString(), RestaurantID: "30000000-0000-4000-8000-000000000001", Name: "Counter one", Prefix: "B", HostID: host, Database: database}
			other := o
			if !identical {
				other.QueueID = uuid.NewString()
				other.Name = "Counter two"
			}
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, options := range []QueueProvisionOptions{o, other} {
				go func() { <-start; results <- ProvisionQueue(ctx, f.db, options) }()
			}
			close(start)
			successes := 0
			for range 2 {
				if err := <-results; err == nil {
					successes++
				} else if err != ErrQueueConfiguration {
					t.Fatalf("unexpected error: %v", err)
				}
			}
			expected := 1
			if identical {
				expected = 2
			}
			if successes != expected {
				t.Fatalf("successful requests: %d, want %d", successes, expected)
			}
			if countSQL(t, f, "SELECT count(*) FROM service_queues WHERE id IN (?,?)", o.QueueID, other.QueueID) != 1 {
				t.Fatal("duplicate or partial queue")
			}
			if countSQL(t, f, "SELECT count(*) FROM operator_queue_permissions WHERE queue_id IN (?,?)", o.QueueID, other.QueueID) != 1 {
				t.Fatal("duplicate or partial grant")
			}
			var after string
			if err := f.db.Raw("SELECT row_to_json(e)::text FROM queue_entries e WHERE id=?", ticket.ID).Scan(&after).Error; err != nil {
				t.Fatal(err)
			}
			if before != after {
				t.Fatal("existing ticket changed")
			}
			if countSQL(t, f, "SELECT last_number FROM queue_day_counters WHERE queue_id=? AND service_date=?", auth.DemoQueueID, ticket.ServiceDate) != 1 {
				t.Fatal("existing counter changed")
			}
			if countSQL(t, f, "SELECT count(*) FROM operator_queue_permissions WHERE user_id=? AND queue_id=?", host, auth.DemoQueueID) != 1 {
				t.Fatal("existing grant changed")
			}
		})
	}
}
