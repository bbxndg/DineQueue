//go:build integration

package queue

import (
	"context"
	"dinequeue.local/api/internal/auth"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestS3OperationsReadGuards(t *testing.T) {
	f := setup(t)
	for _, path := range []string{"history", "operations-report"} {
		for _, tc := range []struct {
			user string
			want int
		}{{"", 401}, {customer1, 403}, {host, 200}} {
			req := httptest.NewRequest("GET", "/api/v1/host/queues/"+auth.DemoQueueID+"/"+path+"?from=2026-01-01&to=2026-01-31", nil)
			if tc.user != "" {
				req.AddCookie(&http.Cookie{Name: f.auth.CookieName, Value: session(t, f, tc.user)})
			}
			res, err := f.app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.want {
				if tc.user == host {
					_, detail := f.service.OperationsHistory(context.Background(), auth.User{ID: host, Role: "HOST"}, auth.DemoQueueID, operationQuery{From: "2026-01-01", To: "2026-01-31", Limit: 20})
					t.Logf("history service diagnostic: %v", detail)
				}
				t.Fatalf("%s user %s: %d want %d", path, tc.user, res.StatusCode, tc.want)
			}
			if tc.want == 200 {
				if res.Header.Get("Cache-Control") != "no-store" {
					t.Fatal("private read cached")
				}
				var body map[string]any
				if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if path == "history" && body["items"] == nil {
					t.Fatal("history must return an array")
				}
			}
			res.Body.Close()
		}
	}
}

func operationGet(t *testing.T, f fixture, token, queueID, path, query string) historyReply {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/host/queues/"+queueID+"/"+path+"?"+query, nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: f.auth.CookieName, Value: token})
	}
	res, err := f.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := historyReply{status: res.StatusCode, cache: res.Header.Get("Cache-Control")}
	if err := json.NewDecoder(res.Body).Decode(&out.body); err != nil {
		t.Fatal(err)
	}
	return out
}

// R01: authorization precedes zone lookup; every read rechecks a revoked grant.
func TestS3OperationsScopeAndValidation(t *testing.T) {
	f := setup(t)
	token := session(t, f, host)
	for _, path := range []string{"history", "operations-report"} {
		for _, tc := range []struct {
			query string
			want  int
		}{
			{"from=2026-01-01&to=2026-01-31", 200},
			{"from=2026-01-01&to=2026-02-01", 400},
			{"from=2026-02-30&to=2026-03-01", 400},
			{"from=2026-01-01&to=2026-01-01&from=2026-01-01", 400},
			{"from=2026-01-01&to=2026-01-01&unknown=1", 400},
			{"from=2026-01-01&to=2026-01-01&zoneId=" + uuid.NewString(), 404},
		} {
			r := operationGet(t, f, token, auth.DemoQueueID, path, tc.query)
			if r.status != tc.want {
				t.Fatalf("%s %s: %d %v", path, tc.query, r.status, r.body)
			}
		}
		other := uuid.NewString()
		r := operationGet(t, f, token, other, path, "from=2026-01-01&to=2026-01-01&zoneId="+uuid.NewString())
		if r.status != 403 {
			t.Fatalf("ungranted queue %d", r.status)
		}
	}
	if err := f.db.Exec("DELETE FROM operator_queue_permissions WHERE user_id=?", host).Error; err != nil {
		t.Fatal(err)
	}
	if r := operationGet(t, f, token, auth.DemoQueueID, "history", "from=2026-01-01&to=2026-01-01"); r.status != 403 {
		t.Fatalf("revoked grant %d", r.status)
	}
}

// R02-R06: real persisted lifecycle, two table members, legacy rows and equal
// event instants. Reading either endpoint must not change tickets or events.
func TestS3OperationsPersistedHistoryAndReport(t *testing.T) {
	f, _, seated := seatedFixture(t)
	closed := mustStep(t, f, "checkout", seated.Assignment)
	cleaning := mustStep(t, f, "start-cleaning", closed.Assignment)
	mustStep(t, f, "finish-cleaning", cleaning.Assignment)
	day := time.Now().UTC().AddDate(0, 0, -2).Format(time.DateOnly)
	q := operationQuery{From: day, To: day, Limit: 2}
	start, end, err := operationWindow(q, "Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	at := start.Add(10 * time.Minute)
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := f.db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE seating_assignments SET held_at=?,hold_expires_at=?,seated_at=?,closed_at=?,cleaning_started_at=?,cleaned_at=?,released_at=? WHERE id=?`, at.Add(-time.Minute), at.Add(time.Minute), at, at.Add(600*time.Second), at.Add(660*time.Second), at.Add(900*time.Second), at.Add(900*time.Second), seated.Assignment.ID)
	exec(`UPDATE queue_entries SET service_date=?::date,joined_at=?,called_at=?,completed_at=? WHERE id=?`, day, at.Add(-180*time.Second), at.Add(-60*time.Second), at, seated.Entry.ID)
	exec("UPDATE operation_events SET occurred_at=? WHERE assignment_id=?", at, seated.Assignment.ID)
	rows := historyRows{f: f, seq: 100}
	legacy := rows.insert(t, newUser(t, f, "CUSTOMER"), "COMPLETED", at.Add(-time.Minute))
	rows.insert(t, newUser(t, f, "CUSTOMER"), "CANCELLED", at.Add(-2*time.Minute))
	rows.insert(t, newUser(t, f, "CUSTOMER"), "NO_SHOW", at.Add(-3*time.Minute))
	// Bangkok service date, independent of UTC date of the synthetic timestamps.
	exec("UPDATE queue_entries SET service_date=?::date", day)
	before := dbSnapshot(t, f)
	seen := map[string]bool{}
	eventCount, legacyCount := 0, 0
	for page := 0; page < 10; page++ {
		out, err := f.service.OperationsHistory(context.Background(), hostUser, auth.DemoQueueID, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range out.Items {
			if seen[item.EventKey] {
				t.Fatal("duplicate history event")
			}
			seen[item.EventKey] = true
			if item.Origin == "EVENT" {
				eventCount++
				if len(item.TableCodes) != 2 {
					t.Fatalf("member codes %v", item)
				}
			} else {
				legacyCount++
			}
			if item.EventKey == "LEGACY_TICKET:"+legacy && !item.OccurredAt.Equal(at.Add(-time.Minute)) {
				t.Fatal("invented legacy completion time")
			}
		}
		if out.NextCursor == nil {
			break
		}
		q.Cursor = *out.NextCursor
	}
	if eventCount != 5 || legacyCount != 3 {
		t.Fatalf("events=%d legacy=%d", eventCount, legacyCount)
	}
	if q.Cursor == "" {
		t.Fatal("fixture did not paginate")
	}
	changed := q
	changed.To = time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	if _, err := f.service.OperationsHistory(context.Background(), hostUser, auth.DemoQueueID, changed); !errors.Is(err, ErrValidation) {
		t.Fatalf("changed cursor scope %v", err)
	}
	q.Cursor = ""
	report, err := f.service.OperationsReport(context.Background(), hostUser, auth.DemoQueueID, q)
	if err != nil {
		t.Fatal(err)
	}
	if report.Counts.Completed != 2 || report.Counts.Cancelled != 1 || report.Counts.NoShow != 1 || report.Counts.SeatedGroups != 1 || report.Counts.ClosedGroups != 1 || report.Metrics.OccupiedTableSeconds != 1200 {
		t.Fatalf("report %+v %+v", report.Counts, report.Metrics)
	}
	if report.Metrics.CleaningSeconds.MeanSeconds == nil || *report.Metrics.CleaningSeconds.MeanSeconds != 240 || report.Coverage.Reason == nil || *report.Coverage.Reason != "HISTORICAL_CONFIGURATION_UNAVAILABLE" {
		t.Fatalf("coverage/duration %+v", report)
	}
	// Fully known synthetic inventory: two in-service tables for exactly 1200 s.
	var restaurant, zone string
	f.db.Raw("SELECT restaurant_id FROM service_queues WHERE id=?", auth.DemoQueueID).Scan(&restaurant)
	f.db.Raw("SELECT zone_id FROM seating_assignments WHERE id=?", seated.Assignment.ID).Scan(&zone)
	exec("DELETE FROM floor_configuration_snapshots WHERE restaurant_id=?", restaurant)
	inventory := fmt.Sprintf(`[{"tableId":"%s","zoneId":"%s","inService":true},{"tableId":"%s","zoneId":"%s","inService":true}]`, uuid.NewString(), zone, uuid.NewString(), zone)
	for _, snapshot := range []struct {
		at     time.Time
		tables string
	}{{start, "[]"}, {at, inventory}, {at.Add(1200 * time.Second), "[]"}} {
		exec("INSERT INTO floor_configuration_snapshots(id,restaurant_id,effective_at,layout_version,tables) VALUES(?,?,?,1,?::jsonb)", uuid.NewString(), restaurant, snapshot.at, snapshot.tables)
	}
	report, err = f.service.OperationsReport(context.Background(), hostUser, auth.DemoQueueID, q)
	if err != nil {
		t.Fatal(err)
	}
	if report.Metrics.Utilization == nil || *report.Metrics.Utilization != 0.5 || *report.Coverage.InServiceTableSeconds != 2400 {
		t.Fatalf("known utilization %+v", report)
	}
	q.ZoneID = zone
	zoneHistory, err := f.service.OperationsHistory(context.Background(), hostUser, auth.DemoQueueID, q)
	if err != nil {
		t.Fatal(err)
	}
	if !zoneHistory.ExcludesUnassigned {
		t.Fatal("missing zone exclusion")
	}
	for _, row := range zoneHistory.Items {
		if row.Origin != "EVENT" {
			t.Fatal("legacy included in zone")
		}
	}
	report, err = f.service.OperationsReport(context.Background(), hostUser, auth.DemoQueueID, q)
	if err != nil {
		t.Fatal(err)
	}
	if report.Counts.Completed != 1 || report.Coverage.ExcludedUnassignedTickets != 3 {
		t.Fatalf("zone isolation %+v", report)
	}
	q.ZoneID = ""
	exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES(?,?,'Shared floor','SH')", uuid.NewString(), restaurant)
	report, err = f.service.OperationsReport(context.Background(), hostUser, auth.DemoQueueID, q)
	if err != nil {
		t.Fatal(err)
	}
	if report.Metrics.Utilization != nil || report.Coverage.Reason == nil || *report.Coverage.Reason != "SHARED_FLOOR_DENOMINATOR_UNDEFINED" || report.Metrics.OccupiedTableSeconds != 1200 {
		t.Fatalf("shared-floor coverage %+v", report)
	}
	if dbSnapshot(t, f) != before {
		t.Fatal("report reads mutated lifecycle data")
	}
	token := session(t, f, host)
	response := operationGet(t, f, token, auth.DemoQueueID, "history", url.Values{"from": {day}, "to": {day}}.Encode())
	if response.status != 200 {
		t.Fatal(response.body)
	}
	payload := fmt.Sprint(response.body)
	for _, secret := range []string{"customerId", "actorId", "email", "metadata", "password"} {
		if strings.Contains(payload, secret) {
			t.Fatalf("history leaked %s", secret)
		}
	}
	_ = end
}

// Snapshot writes participate in the caller's configuration transaction.
func TestS3OperationsConfigurationSnapshotRollback(t *testing.T) {
	f, _ := seatingFixture(t)
	var restaurant string
	f.db.Raw("SELECT restaurant_id FROM service_queues WHERE id=?", auth.DemoQueueID).Scan(&restaurant)
	before := countSQL(t, f, "SELECT count(*) FROM floor_configuration_snapshots")
	rollback := errors.New("synthetic rollback")
	err := f.db.Transaction(func(tx *gorm.DB) error {
		if err := RecordFloorConfigurationSnapshot(context.Background(), tx, restaurant); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) || countSQL(t, f, "SELECT count(*) FROM floor_configuration_snapshots") != before {
		t.Fatal("snapshot escaped rollback", err)
	}
}
