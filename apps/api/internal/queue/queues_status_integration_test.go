//go:build integration

package queue

import (
	"context"
	"dinequeue.local/api/internal/auth"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func TestS3ProvisionQueueAndPosition(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var name string
	f.db.Raw("SELECT current_database()").Scan(&name)
	o := QueueProvisionOptions{QueueID: "10000000-0000-4000-8000-0000000000a9", RestaurantID: "30000000-0000-4000-8000-000000000001", Name: "Second counter", Prefix: "B", HostID: host, Database: name}
	if err := ProvisionQueue(ctx, f.db, o); err != nil {
		t.Fatal(err)
	}
	a, err := f.service.Join(ctx, auth.User{ID: customer1, Role: "CUSTOMER"}, auth.DemoQueueID, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.service.Join(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, auth.DemoQueueID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec("UPDATE queue_entries SET is_ready=true WHERE queue_id=?", auth.DemoQueueID).Error; err != nil {
		t.Fatal(err)
	}
	ticket, err := f.service.EntryDetail(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, b.ID)
	if err != nil || ticket.Position == nil || *ticket.Position != 2 || ticket.ObservedAt.IsZero() {
		t.Fatalf("position: %+v %v", ticket, err)
	}
	second, err := f.service.Join(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, o.QueueID, 2)
	if err != nil || second.TicketCode != "B-001" {
		t.Fatalf("independent number: %+v %v", second, err)
	}
	if err := ProvisionQueue(ctx, f.db, o); err != nil {
		t.Fatal(err)
	}
	next, err := f.service.Join(ctx, auth.User{ID: customer1, Role: "CUSTOMER"}, o.QueueID, 2)
	if err != nil || next.TicketCode != "B-002" {
		t.Fatalf("counter reset: %+v %v", next, err)
	}
	if err := f.db.Exec("UPDATE queue_entries SET is_ready=false WHERE id=?", a.ID).Error; err != nil {
		t.Fatal(err)
	}
	ticket, err = f.service.EntryDetail(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, b.ID)
	if err != nil || ticket.Position == nil || *ticket.Position != 1 {
		t.Fatalf("ready order: %+v %v", ticket, err)
	}
	upper := o
	upper.QueueID = strings.ToUpper(o.QueueID)
	if err := ProvisionQueue(ctx, f.db, upper); err != nil {
		t.Fatal(err)
	}
	changed := o
	changed.Prefix = "C"
	if ProvisionQueue(ctx, f.db, changed) == nil {
		t.Fatal("incompatible setup accepted")
	}
	changed = o
	changed.Database = "wrong_test"
	if ProvisionQueue(ctx, f.db, changed) == nil {
		t.Fatal("wrong database accepted")
	}
	changed = o
	changed.Environment = "production"
	if ProvisionQueue(ctx, f.db, changed) == nil {
		t.Fatal("production consent missing")
	}
	if _, err = f.service.EntryDetail(ctx, auth.User{ID: customer1, Role: "CUSTOMER"}, b.ID); err != ErrNotFound {
		t.Fatal("ownership widened")
	}
}

func TestS3CrossQueueHoldRace(t *testing.T) {
	f, r1 := seatingFixture(t)
	q2 := uuid.NewString()
	if err := f.db.Exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix,operations_mode) SELECT ?,restaurant_id,'Second counter','B','SEATING' FROM service_queues WHERE id=?", q2, auth.DemoQueueID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.WaitingEntries(context.Background(), auth.User{ID: host, Role: "HOST"}, q2); err != auth.ErrForbidden {
		t.Fatalf("ungranted queue: %v", err)
	}
	if err := f.db.Exec("INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES (?,?)", host, q2).Error; err != nil {
		t.Fatal(err)
	}
	id := waitingEntry(t, f, q2, 1, time.Now())
	if err := f.db.Exec("UPDATE queue_entries SET party_size=10 WHERE id=?", id).Error; err != nil {
		t.Fatal(err)
	}
	r2 := r1
	r2.EntryID = id
	r2.IdempotencyKey = uuid.NewString()
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, req := range []CallHoldRequest{r1, r2} {
		q := []string{auth.DemoQueueID, q2}[i]
		go func() {
			<-start
			_, err := f.service.CallHold(context.Background(), auth.User{ID: host, Role: "HOST"}, q, req)
			results <- err
		}()
	}
	close(start)
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else if err != matchError("TABLE_NOT_AVAILABLE") {
			t.Fatalf("unexpected race error: %v", err)
		}
	}
	if successes != 1 || countSQL(t, f, "SELECT count(*) FROM seating_assignments WHERE status='HELD'") != 1 || countSQL(t, f, "SELECT count(*) FROM dining_tables WHERE status='HELD'") != 2 {
		t.Fatal("duplicate or partial hold")
	}
}

func TestS3PositionSnapshotBoundaries(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a, err := f.service.Join(ctx, auth.User{ID: customer1, Role: "CUSTOMER"}, auth.DemoQueueID, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.service.Join(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, auth.DemoQueueID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec("UPDATE queue_entries SET is_ready=true, joined_at=? WHERE queue_id=?", a.JoinedAt, auth.DemoQueueID).Error; err != nil {
		t.Fatal(err)
	}
	got, err := f.service.EntryDetail(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, b.ID)
	want := 1
	if a.ID < b.ID {
		want = 2
	}
	if err != nil || got.Position == nil || *got.Position != want {
		t.Fatalf("UUID tie: %+v %v", got, err)
	}
	if err := f.db.Exec("UPDATE queue_entries SET service_date=service_date-1 WHERE id=?", a.ID).Error; err != nil {
		t.Fatal(err)
	}
	got, err = f.service.EntryDetail(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, b.ID)
	if err != nil || got.Position == nil || *got.Position != 1 {
		t.Fatalf("service-day isolation: %+v %v", got, err)
	}
	if err := f.db.Exec("UPDATE service_queues SET operations_mode='SEATING' WHERE id=?", auth.DemoQueueID).Error; err != nil {
		t.Fatal(err)
	}
	got, err = f.service.EntryDetail(ctx, auth.User{ID: customer2, Role: "CUSTOMER"}, b.ID)
	if err != nil || got.Position != nil || got.PositionReason != "TABLE_DEPENDENT" {
		t.Fatalf("seating rank: %+v %v", got, err)
	}
}
