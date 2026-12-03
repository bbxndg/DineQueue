//go:build integration

package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"dinequeue.local/api/internal/auth"
	"github.com/google/uuid"
)

// Sprint 3 Feat 6 / F-12 public now-serving display (S3-AC-08, P01-P03 API part).

type rawReply struct {
	status  int
	body    []byte
	headers http.Header
}

func (r rawReply) json(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatalf("json %s: %v", r.body, err)
	}
	return out
}

func doRaw(t *testing.T, f fixture, method, path, body string, header map[string]string, cookie string) rawReply {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: f.auth.CookieName, Value: cookie})
	}
	res, err := f.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return rawReply{status: res.StatusCode, body: data, headers: res.Header}
}

func publicDisplay(t *testing.T, f fixture, slug string, cookie string) rawReply {
	t.Helper()
	return doRaw(t, f, "GET", "/api/v1/public/displays/"+slug+"/now-serving", "", nil, cookie)
}

func putDisplay(t *testing.T, f fixture, queue, token, body string, csrf bool) rawReply {
	t.Helper()
	h := map[string]string{}
	if csrf {
		h["Origin"] = testOrigin
		h["X-CSRF-Token"] = auth.CSRFToken(token)
	}
	return doRaw(t, f, "PUT", hostPath(queue, "/display-settings"), body, h, token)
}

func displayBody(version int64, enabled bool, slug string) string {
	return fmt.Sprintf(`{"expectedVersion":%d,"enabled":%t,"slug":%q}`, version, enabled, slug)
}

// displayHost returns a Host token holding both the queue grant and the
// restaurant configuration grant (the Feat 5 permission model).
func displayHost(t *testing.T, f fixture) string {
	t.Helper()
	grantConfiguration(t, f, demoRestaurant, host, false)
	return session(t, f, host)
}

func keysOf(t *testing.T, v any, prefix string, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			out[prefix+k] = true
			keysOf(t, child, prefix+k+".", out)
		}
	case []any:
		for _, child := range x {
			keysOf(t, child, prefix, out)
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// P01: default-off, unknown/disabled 404, malformed 400, enabled exact DTO, duplicate/stale 409,
// lifecycle propagation (complete and no-show remove the code).
func TestF12PublicDisplayLifecycle(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	called := joinAs(t, f)
	if res := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); res.status != 200 {
		t.Fatalf("call %d", res.status)
	}
	code := called.body["ticketCode"].(string)

	// Default off: a CALLED ticket exists but no display is configured.
	if r := publicDisplay(t, f, "front-door", ""); r.status != 404 {
		t.Fatalf("unconfigured %d %s", r.status, r.body)
	}
	get := doRaw(t, f, "GET", hostPath(auth.DemoQueueID, "/display-settings"), "", nil, token)
	if get.status != 200 || string(get.body) != `{"enabled":false,"slug":null,"version":0}` {
		t.Fatalf("default settings %d %s", get.status, get.body)
	}
	// Saved but disabled is still 404.
	r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, false, "front-door"), true)
	if r.status != 200 || string(r.body) != `{"enabled":false,"slug":"front-door","version":1}` {
		t.Fatalf("save disabled %d %s", r.status, r.body)
	}
	if r := publicDisplay(t, f, "front-door", ""); r.status != 404 {
		t.Fatalf("disabled %d %s", r.status, r.body)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(1, true, "front-door"), true); r.status != 200 || string(r.body) != `{"enabled":true,"slug":"front-door","version":2}` {
		t.Fatalf("enable %d %s", r.status, r.body)
	}
	pub := publicDisplay(t, f, "front-door", "")
	want := fmt.Sprintf(`{"tickets":[{"serviceDate":%q,"ticketCode":%q,"status":"CALLED"}],"waiting":[]}`, called.body["serviceDate"], code)
	if pub.status != 200 || string(pub.body) != want {
		t.Fatalf("enabled %d %s want %s", pub.status, pub.body, want)
	}
	if r := publicDisplay(t, f, "other-door", ""); r.status != 404 {
		t.Fatalf("unknown %d", r.status)
	}
	for _, bad := range []string{"Front-Door", "ab", "-abc", "a_b", "abc.def", strings.Repeat("a", 65), "abc%20d"} {
		if r := publicDisplay(t, f, bad, ""); r.status != 400 || r.json(t)["error"].(map[string]any)["code"] != "VALIDATION_ERROR" {
			t.Fatalf("malformed %q -> %d %s", bad, r.status, r.body)
		}
	}
	// Stale version and duplicate slug on another queue are 409 with no change.
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(1, false, "front-door"), true); r.status != 409 || r.json(t)["error"].(map[string]any)["code"] != "STALE_SETTINGS" {
		t.Fatalf("stale %d %s", r.status, r.body)
	}
	q2 := uuid.NewString()
	if err := f.db.Exec("INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) SELECT ?,restaurant_id,'Second display queue','D' FROM service_queues WHERE id=?", q2, auth.DemoQueueID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec("INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES(?,?)", host, q2).Error; err != nil {
		t.Fatal(err)
	}
	if r := putDisplay(t, f, q2, token, displayBody(0, true, "front-door"), true); r.status != 409 || r.json(t)["error"].(map[string]any)["code"] != "DISPLAY_SLUG_TAKEN" {
		t.Fatalf("duplicate %d %s", r.status, r.body)
	}
	if n := countSQL(t, f, "SELECT count(*) FROM queue_display_settings WHERE queue_id=?", q2); n != 0 {
		t.Fatal("duplicate slug wrote a row")
	}

	// Completion removes the code; a later call shows the new code only.
	if res := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/entries/"+called.body["id"].(string)+"/complete"), session(t, f, host), true); res.status != 200 {
		t.Fatalf("complete %d", res.status)
	}
	if r := publicDisplay(t, f, "front-door", ""); string(r.body) != `{"tickets":[],"waiting":[]}` {
		t.Fatalf("after complete %s", r.body)
	}
	next := joinAs(t, f)
	if res := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); res.status != 200 {
		t.Fatalf("call 2 %d", res.status)
	}
	if r := publicDisplay(t, f, "front-door", ""); !strings.Contains(string(r.body), next.body["ticketCode"].(string)) || strings.Contains(string(r.body), code) {
		t.Fatalf("second call %s", r.body)
	}
	// A no-show (terminal) also removes it.
	if err := f.db.Exec("UPDATE queue_entries SET status='NO_SHOW',no_show_at=called_at,no_show_by=called_by,no_show_reason='CUSTOMER_ABSENT',version=version+1 WHERE id=?", next.body["id"]).Error; err != nil {
		t.Fatal(err)
	}
	if r := publicDisplay(t, f, "front-door", ""); string(r.body) != `{"tickets":[],"waiting":[]}` {
		t.Fatalf("after no-show %s", r.body)
	}
	// Disabling makes the slug 404 again; settings persist for a fresh service instance.
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(2, false, "front-door"), true); r.status != 200 {
		t.Fatalf("disable %d", r.status)
	}
	if r := publicDisplay(t, f, "front-door", ""); r.status != 404 {
		t.Fatalf("disabled again %d", r.status)
	}
	fresh, err := NewService(NewRepository(f.db)).DisplaySettings(context.Background(), auth.User{ID: host, Role: "HOST"}, auth.DemoQueueID)
	if err != nil || fresh.Enabled || fresh.Slug == nil || *fresh.Slug != "front-door" || fresh.Version != 3 {
		t.Fatalf("persisted %+v %v", fresh, err)
	}
}

// P02: exact key allowlists, no private values in any public response, no cookies, no-store.
func TestF12PublicResponsesExposeNoPrivateData(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	called := joinAs(t, f)
	if res := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); res.status != 200 {
		t.Fatalf("call %d", res.status)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "lobby-1"), true); r.status != 200 {
		t.Fatalf("enable %d %s", r.status, r.body)
	}
	waiting := joinAs(t, f)
	var private []string
	var emails, names []string
	f.db.Raw("SELECT email FROM users").Scan(&emails)
	f.db.Raw("SELECT display_name FROM users").Scan(&names)
	private = append(private, emails...)
	private = append(private, names...)
	private = append(private, auth.DemoQueueID, demoRestaurant, called.body["id"].(string), host, customer1, token, auth.CSRFToken(token),
		waiting.body["id"].(string), "Walk-in Dining", "DineQueue Demo", "joinedAt", "calledAt", "queueId", "customerId", "partySize", "isReady")
	// Success, unknown, disabled-equivalent and malformed responses, with and without a session cookie.
	cases := []struct {
		slug    string
		status  int
		allowed []string
	}{
		{"lobby-1", 200, []string{"tickets", "tickets.serviceDate", "tickets.status", "tickets.ticketCode", "waiting", "waiting.serviceDate", "waiting.status", "waiting.ticketCode"}},
		{"no-such-display", 404, []string{"error", "error.code", "error.message", "error.requestId"}},
		{"BAD", 400, []string{"error", "error.code", "error.message", "error.requestId"}},
	}
	for _, c := range cases {
		for _, cookie := range []string{"", token} {
			r := publicDisplay(t, f, c.slug, cookie)
			if r.status != c.status {
				t.Fatalf("%s status %d %s", c.slug, r.status, r.body)
			}
			keys := map[string]bool{}
			keysOf(t, r.json(t), "", keys)
			if got := sortedKeys(keys); fmt.Sprint(got) != fmt.Sprint(c.allowed) {
				t.Fatalf("%s keys %v want %v", c.slug, got, c.allowed)
			}
			for _, secret := range private {
				if secret != "" && strings.Contains(string(r.body), secret) {
					t.Fatalf("%s leaked %q: %s", c.slug, secret, r.body)
				}
			}
			if r.headers.Get("Set-Cookie") != "" || !strings.Contains(r.headers.Get("Cache-Control"), "no-store") {
				t.Fatalf("%s headers %v", c.slug, r.headers)
			}
		}
	}
	// No discovery through a private queue ID.
	if r := publicDisplay(t, f, auth.DemoQueueID, ""); r.status != 400 {
		t.Fatalf("queue id as slug %d %s", r.status, r.body)
	}
	if r := doRaw(t, f, "GET", "/api/v1/public/queues/"+auth.DemoQueueID+"/now-serving", "", nil, ""); r.status != 404 {
		t.Fatalf("queue-id public route %d", r.status)
	}
}

// P02: settings writes require configuration + queue grants, a session, CSRF/Origin and a strict body.
func TestF12DisplaySettingsPermissionsAndValidation(t *testing.T) {
	f := setup(t)
	queueOnly := session(t, f, host) // queue grant, no configuration grant yet
	path := "/display-settings"
	if r := doRaw(t, f, "GET", hostPath(auth.DemoQueueID, path), "", nil, queueOnly); r.status != 403 {
		t.Fatalf("queue-only GET %d %s", r.status, r.body)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, queueOnly, displayBody(0, true, "lobby-2"), true); r.status != 403 {
		t.Fatalf("queue-only PUT %d %s", r.status, r.body)
	}
	token := displayHost(t, f)
	// Configuration grant but no queue grant.
	grantConfiguration(t, f, demoRestaurant, otherHost, false)
	if r := putDisplay(t, f, auth.DemoQueueID, session(t, f, otherHost), displayBody(0, true, "lobby-2"), true); r.status != 403 {
		t.Fatalf("config-only PUT %d %s", r.status, r.body)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, session(t, f, customer1), displayBody(0, true, "lobby-2"), true); r.status != 403 {
		t.Fatalf("customer PUT %d", r.status)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, "", displayBody(0, true, "lobby-2"), false); r.status != 401 {
		t.Fatalf("anonymous PUT %d", r.status)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "lobby-2"), false); r.status != 403 || r.json(t)["error"].(map[string]any)["code"] != "CSRF_REJECTED" {
		t.Fatalf("missing CSRF %d %s", r.status, r.body)
	}
	foreign := doRaw(t, f, "PUT", hostPath(auth.DemoQueueID, path), displayBody(0, true, "lobby-2"), map[string]string{"Origin": "https://evil.example", "X-CSRF-Token": auth.CSRFToken(token)}, token)
	if foreign.status != 403 {
		t.Fatalf("foreign Origin %d", foreign.status)
	}
	for _, bad := range []string{
		`{}`, `{"expectedVersion":0,"enabled":true}`, `{"expectedVersion":0,"slug":"lobby-2"}`,
		`{"expectedVersion":-1,"enabled":true,"slug":"lobby-2"}`, `{"expectedVersion":0.5,"enabled":true,"slug":"lobby-2"}`,
		`{"expectedVersion":0,"enabled":"yes","slug":"lobby-2"}`, `{"expectedVersion":0,"enabled":true,"slug":"Lobby"}`,
		`{"expectedVersion":0,"enabled":true,"slug":"lobby-2","queueId":"x"}`, `{"expectedVersion":0,"enabled":true,"enabled":false,"slug":"lobby-2"}`,
		`{"expectedVersion":0,"enabled":true,"slug":null}`, `[]`,
		`{"expectedVersion":0,"enabled":true,"slug":"` + auth.DemoQueueID + `"}`,
	} {
		if r := putDisplay(t, f, auth.DemoQueueID, token, bad, true); r.status != 400 || r.json(t)["error"].(map[string]any)["code"] != "VALIDATION_ERROR" {
			t.Fatalf("invalid %s -> %d %s", bad, r.status, r.body)
		}
	}
	if n := countSQL(t, f, "SELECT count(*) FROM queue_display_settings"); n != 0 {
		t.Fatal("rejected writes created settings")
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "lobby-2"), true); r.status != 200 {
		t.Fatalf("granted PUT %d %s", r.status, r.body)
	}
	// Revoking the configuration grant removes write access immediately.
	grantConfiguration(t, f, demoRestaurant, host, true)
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(1, false, "lobby-2"), true); r.status != 403 {
		t.Fatalf("revoked PUT %d %s", r.status, r.body)
	}
	if r := publicDisplay(t, f, "lobby-2", ""); r.status != 200 {
		t.Fatalf("existing enabled display stays readable %d", r.status)
	}
}

// Optimistic concurrency: two writers with the same expected version, exactly one wins.
func TestF12DisplaySettingsConcurrentWriters(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, slug := range []string{"door-a", "door-b"} {
		go func(slug string) {
			<-start
			results <- putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, slug), true).status
		}(slug)
	}
	close(start)
	got := []int{<-results, <-results}
	sort.Ints(got)
	if got[0] != 200 || got[1] != 409 {
		t.Fatalf("concurrent writers %v", got)
	}
	if n := countSQL(t, f, "SELECT count(*) FROM queue_display_settings WHERE queue_id=? AND version=1", auth.DemoQueueID); n != 1 {
		t.Fatal("expected exactly one committed version")
	}
}

// Review #78 (1): every accepted settings change appends an audit row in the same
// transaction; rejected writes add none; the audit is append-only and an audit
// failure rolls the settings change back.
func TestF12DisplaySettingsAudit(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, false, "audit-door"), true); r.status != 200 {
		t.Fatalf("first %d %s", r.status, r.body)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(1, true, "audit-door-2"), true); r.status != 200 {
		t.Fatalf("second %d %s", r.status, r.body)
	}
	// Rejected writes: stale, invalid, missing CSRF.
	putDisplay(t, f, auth.DemoQueueID, token, displayBody(1, false, "audit-door-3"), true)
	putDisplay(t, f, auth.DemoQueueID, token, `{}`, true)
	putDisplay(t, f, auth.DemoQueueID, token, displayBody(2, false, "audit-door-3"), false)
	type row struct {
		ActorID       string
		Version       int64
		EnabledBefore *bool
		SlugBefore    *string
		EnabledAfter  bool
		SlugAfter     string
	}
	var rows []row
	if err := f.db.Raw("SELECT actor_id,version,enabled_before,slug_before,enabled_after,slug_after FROM queue_display_audit WHERE queue_id=? ORDER BY version", auth.DemoQueueID).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("audit rows %+v", rows)
	}
	first, second := rows[0], rows[1]
	if first.ActorID != host || first.Version != 1 || first.EnabledBefore != nil || first.SlugBefore != nil || first.EnabledAfter || first.SlugAfter != "audit-door" {
		t.Fatalf("first audit %+v", first)
	}
	if second.Version != 2 || second.EnabledBefore == nil || *second.EnabledBefore || *second.SlugBefore != "audit-door" || !second.EnabledAfter || second.SlugAfter != "audit-door-2" {
		t.Fatalf("second audit %+v", second)
	}
	if err := f.db.Exec("UPDATE queue_display_audit SET slug_after='tampered'").Error; err == nil {
		t.Fatal("audit must be append-only")
	}
	// Injected audit failure: generic 500 and no settings change.
	if err := f.db.Exec(`CREATE FUNCTION reject_display_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected test failure'; END $$; CREATE TRIGGER reject_display_audit BEFORE INSERT ON queue_display_audit FOR EACH ROW EXECUTE FUNCTION reject_display_audit()`).Error; err != nil {
		t.Fatal(err)
	}
	r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(2, false, "audit-door-4"), true)
	if r.status != 500 || strings.Contains(string(r.body), "injected") {
		t.Fatalf("audit failure %d %s", r.status, r.body)
	}
	if n := countSQL(t, f, "SELECT count(*) FROM queue_display_settings WHERE queue_id=? AND version=2 AND enabled AND slug='audit-door-2'", auth.DemoQueueID); n != 1 {
		t.Fatal("audit failure must roll back the settings change")
	}
}

// Review #78 (2): the public read is rate limited per client IP (120/min) with a
// 429 in the normal envelope; protected routes are unaffected.
func TestF12PublicReadRateLimit(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "busy-door"), true); r.status != 200 {
		t.Fatalf("enable %d", r.status)
	}
	for i := 0; i < 120; i++ {
		if r := publicDisplay(t, f, "busy-door", ""); r.status != 200 {
			t.Fatalf("request %d: %d", i+1, r.status)
		}
	}
	r := publicDisplay(t, f, "busy-door", "")
	if r.status != 429 || r.headers.Get("Retry-After") == "" {
		t.Fatalf("over limit %d %v", r.status, r.headers)
	}
	keys := map[string]bool{}
	keysOf(t, r.json(t), "", keys)
	if fmt.Sprint(sortedKeys(keys)) != "[error error.code error.message error.requestId]" || r.json(t)["error"].(map[string]any)["code"] != "RATE_LIMITED" {
		t.Fatalf("429 body %s", r.body)
	}
	// Malformed and unknown slugs count too, so enumeration is bounded as well.
	if r := publicDisplay(t, f, "other-door", ""); r.status != 429 {
		t.Fatalf("unknown slug over limit %d", r.status)
	}
	if r := doRaw(t, f, "GET", hostPath(auth.DemoQueueID, "/display-settings"), "", nil, token); r.status != 200 {
		t.Fatalf("protected route limited %d", r.status)
	}
}

// Waiting is join-ordered and excludes terminal rows; calls are latest first.
func TestF12PublicWaitingOrder(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "waiting-board"), true); r.status != 200 {
		t.Fatal(r.status)
	}
	first := joinAs(t, f)
	if r := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); r.status != 200 {
		t.Fatal(r.status)
	}
	second := joinAs(t, f)
	out, err := f.service.NowServing(context.Background(), "waiting-board")
	if err != nil || len(out.Tickets) != 1 || len(out.Waiting) != 1 || out.Waiting[0].TicketCode != second.body["ticketCode"] {
		t.Fatalf("snapshot %+v %v", out, err)
	}
	third := joinAs(t, f)
	out, err = f.service.NowServing(context.Background(), "waiting-board")
	if err != nil || len(out.Waiting) != 2 || out.Waiting[0].TicketCode != second.body["ticketCode"] || out.Waiting[1].TicketCode != third.body["ticketCode"] {
		t.Fatalf("waiting order %+v %v", out, err)
	}
	if r := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/entries/"+first.body["id"].(string)+"/complete"), session(t, f, host), true); r.status != 200 {
		t.Fatal(r.status)
	}
	if r := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); r.status != 200 {
		t.Fatal(r.status)
	}
	out, err = f.service.NowServing(context.Background(), "waiting-board")
	if err != nil || len(out.Tickets) != 1 || out.Tickets[0].TicketCode != second.body["ticketCode"] || len(out.Waiting) != 1 || out.Waiting[0].TicketCode != third.body["ticketCode"] {
		t.Fatalf("transition %+v %v", out, err)
	}
}

func TestF12PublicDisplayDistinguishesDailyNumbers(t *testing.T) {
	f := setup(t)
	token := displayHost(t, f)
	first := joinAs(t, f)
	if r := hostCall(t, f, "POST", hostPath(auth.DemoQueueID, "/call-next"), session(t, f, host), true); r.status != 200 {
		t.Fatal(r.status)
	}
	second := joinAs(t, f)
	if err := f.db.Exec(`UPDATE queue_entries SET service_date=service_date+1,sequence_number=1,joined_at=joined_at+interval '1 day' WHERE id=?`, second.body["id"]).Error; err != nil {
		t.Fatal(err)
	}
	if r := putDisplay(t, f, auth.DemoQueueID, token, displayBody(0, true, "date-boundary"), true); r.status != 200 {
		t.Fatal(r.status)
	}
	r := publicDisplay(t, f, "date-boundary", "")
	if r.status != 200 {
		t.Fatal(r.status)
	}
	payload := r.json(t)
	called := payload["tickets"].([]any)[0].(map[string]any)
	waiting := payload["waiting"].([]any)[0].(map[string]any)
	if called["ticketCode"] != first.body["ticketCode"] || waiting["ticketCode"] != called["ticketCode"] {
		t.Fatalf("wrong test codes %s", r.body)
	}
	if called["serviceDate"] == nil || waiting["serviceDate"] == nil || called["serviceDate"] == waiting["serviceDate"] {
		t.Fatalf("daily numbers not distinguished: %s", r.body)
	}
}
