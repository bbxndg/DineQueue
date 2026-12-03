//go:build integration

package queue

import (
	"context"
	"dinequeue.local/api/internal/auth"
	"fmt"
	"github.com/google/uuid"
	"testing"
	"time"
)

func hostCancelPost(t *testing.T, f fixture, q, id, token, body string, csrf bool) reply {
	return configRequest(t, f, "POST", hostPath(q, "/entries/"+id+"/cancel"), token, body, csrf)
}

func TestHostCancelWaitingAudit(t *testing.T) {
	f := setup(t)
	ticket := joinAs(t, f)
	id := ticket.body["id"].(string)
	token := session(t, f, host)
	r := hostCancelPost(t, f, auth.DemoQueueID, id, token, `{"reasonCode":"CUSTOMER_LEFT"}`, true)
	if r.status != 200 || r.body["status"] != "CANCELLED" {
		t.Fatalf("cancel %d %v", r.status, r.body)
	}
	if countSQL(t, f, "SELECT count(*) FROM queue_entries WHERE id=? AND status='CANCELLED' AND cancelled_by=? AND cancelled_at IS NOT NULL AND cancel_reason='CUSTOMER_LEFT'", id, host) != 1 {
		t.Fatal("missing persisted Host cancellation")
	}
	if countSQL(t, f, "SELECT count(*) FROM operation_events WHERE entry_id=? AND action='HOST_CANCEL' AND actor_id=? AND assignment_id IS NULL AND metadata->>'reasonCode'='CUSTOMER_LEFT'", id, host) != 1 {
		t.Fatal("missing audit")
	}
	if r := hostCancelPost(t, f, auth.DemoQueueID, id, token, `{"reasonCode":"CUSTOMER_LEFT"}`, true); r.status != 409 {
		t.Fatal("repeat must be refused", r.status)
	}
	for _, private := range []string{"cancelledBy", "customerId", "cancel_reason"} {
		if _, exists := r.body[private]; exists {
			t.Fatal("private response field", private)
		}
	}
}

func TestHostCancelModesReadinessAndClosedQueue(t *testing.T) {
	for _, mode := range []string{"MANUAL", "SEATING"} {
		for _, ready := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", mode, ready), func(t *testing.T) {
				f := setup(t)
				ticket := joinAs(t, f)
				id := ticket.body["id"].(string)
				f.db.Exec("UPDATE service_queues SET operations_mode=?,is_active=false WHERE id=?", mode, auth.DemoQueueID)
				f.db.Exec("UPDATE queue_entries SET is_ready=? WHERE id=?", ready, id)
				r := hostCancelPost(t, f, auth.DemoQueueID, id, session(t, f, host), `{"reasonCode":"QUEUE_CLEANUP"}`, true)
				if r.status != 200 {
					t.Fatalf("cancel %d %v", r.status, r.body)
				}
				if r.body["ticketCode"] != ticket.body["ticketCode"] || r.body["joinedAt"] != ticket.body["joinedAt"] {
					t.Fatal("rewrote historical ticket fields")
				}
			})
		}
	}
}

func TestHostCancelPermissionAndValidation(t *testing.T) {
	f := setup(t)
	ticket := joinAs(t, f)
	id := ticket.body["id"].(string)
	token := session(t, f, host)
	for _, c := range []struct {
		token  string
		csrf   bool
		status int
	}{{"", true, 401}, {session(t, f, customer1), true, 403}, {session(t, f, newUser(t, f, "HOST")), true, 403}, {token, false, 403}} {
		if r := hostCancelPost(t, f, auth.DemoQueueID, id, c.token, `{"reasonCode":"CUSTOMER_LEFT"}`, c.csrf); r.status != c.status {
			t.Fatalf("permission %d want %d", r.status, c.status)
		}
	}
	for _, body := range []string{`{}`, `{"reasonCode":"INVALID"}`, `{"reasonCode":"CUSTOMER_LEFT","role":"HOST"}`, `{"reasonCode":"CUSTOMER_LEFT","reasonCode":"CUSTOMER_REQUEST"}`} {
		if r := hostCancelPost(t, f, auth.DemoQueueID, id, token, body, true); r.status != 400 {
			t.Fatal("validation", r.status)
		}
	}
	for _, entry := range []string{"invalid", uuid.NewString()} {
		if r := hostCancelPost(t, f, auth.DemoQueueID, entry, token, `{"reasonCode":"CUSTOMER_LEFT"}`, true); r.status != 404 {
			t.Fatal("missing", r.status)
		}
	}
	other := uuid.NewString()
	f.db.Exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES(?,?,'Other','O')", other, demoRestaurant)
	foreign := waitingEntry(t, f, other, 1, time.Now())
	if r := hostCancelPost(t, f, auth.DemoQueueID, foreign, token, `{"reasonCode":"CUSTOMER_LEFT"}`, true); r.status != 404 {
		t.Fatal("foreign entry", r.status)
	}
	if countSQL(t, f, "SELECT count(*) FROM queue_entries WHERE id=? AND status='WAITING' AND cancel_reason IS NULL", id) != 1 {
		t.Fatal("refused requests changed ticket")
	}
}

func TestHostCancelCalledSeatedAndTerminalRefused(t *testing.T) {
	f, request := seatingFixture(t)
	held := mustHold(t, f, request)
	token := session(t, f, host)
	for _, state := range []string{"CALLED", "COMPLETED"} {
		before := floorDump(t, f)
		if r := hostCancelPost(t, f, auth.DemoQueueID, request.EntryID, token, `{"reasonCode":"CUSTOMER_LEFT"}`, true); r.status != 409 {
			t.Fatal(state, r.status)
		}
		if floorDump(t, f) != before {
			t.Fatal("refused cancellation changed lifecycle")
		}
		if state == "CALLED" {
			if _, err := f.service.Seat(context.Background(), hostUser, auth.DemoQueueID, held.Assignment.ID, ActionVersion{ExpectedVersion: held.Assignment.Version, IdempotencyKey: uuid.NewString()}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHostCancelAuditFailureRollsBack(t *testing.T) {
	f := setup(t)
	ticket := joinAs(t, f)
	id := ticket.body["id"].(string)
	if err := f.db.Exec(`CREATE FUNCTION reject_host_cancel() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit fixture failure'; END $$;
 CREATE TRIGGER reject_host_cancel BEFORE INSERT ON operation_events FOR EACH ROW EXECUTE FUNCTION reject_host_cancel();`).Error; err != nil {
		t.Fatal(err)
	}
	before := floorDump(t, f)
	r := hostCancelPost(t, f, auth.DemoQueueID, id, session(t, f, host), `{"reasonCode":"CUSTOMER_LEFT"}`, true)
	if r.status != 500 {
		t.Fatal("failed audit must fail operation", r.status)
	}
	if floorDump(t, f) != before {
		t.Fatal("audit failure partially committed")
	}
}

func TestHostCancelRacesWithCalling(t *testing.T) {
	for _, seating := range []bool{false, true} {
		t.Run(fmt.Sprint(seating), func(t *testing.T) {
			var f fixture
			var req CallHoldRequest
			var id string
			if seating {
				f, req = seatingFixture(t)
				id = req.EntryID
			} else {
				f = setup(t)
				id = joinAs(t, f).body["id"].(string)
			}
			start := make(chan struct{})
			results := make(chan error, 2)
			go func() {
				<-start
				_, err := f.service.HostCancel(context.Background(), hostUser, auth.DemoQueueID, id, "CUSTOMER_LEFT")
				results <- err
			}()
			go func() {
				<-start
				var err error
				if seating {
					_, err = f.service.CallHold(context.Background(), hostUser, auth.DemoQueueID, req)
				} else {
					_, err = f.service.CallNext(context.Background(), hostUser, auth.DemoQueueID)
				}
				results <- err
			}()
			close(start)
			a, b := <-results, <-results
			if (a == nil) == (b == nil) {
				t.Fatalf("expected exactly one winner: %v %v", a, b)
			}
			if countSQL(t, f, "SELECT count(*) FROM queue_entries WHERE id=? AND status IN ('CANCELLED','CALLED')", id) != 1 {
				t.Fatal("invalid final state")
			}
			var state string
			f.db.Raw("SELECT status FROM queue_entries WHERE id=?", id).Scan(&state)
			if state == "CANCELLED" {
				if countSQL(t, f, "SELECT count(*) FROM seating_assignments WHERE entry_id=?", id) != 0 {
					t.Fatal("cancel left assignment")
				}
			}
		})
	}
}
