// Command loadgen is the Sprint 3 G02 local read-load generator (F-13).
//
//	go run ./cmd/loadgen prepare -customers 12 -hosts 8 -history 300 -tokens tokens.json -sql setup.sql
//	psql <disposable _test database> -f setup.sql
//	go run ./cmd/loadgen run -base http://127.0.0.1:18087 -tokens tokens.json -warmup 30s -duration 5m
//
// prepare writes synthetic users, sessions (random opaque tokens, stored only as
// SHA-256 hashes like the API) and terminal history to a SQL file for a disposable
// seeded test database; it never connects to a database itself. Token and SQL files
// grant sessions, so keep them outside the repository and delete them afterwards.
// run starts closed-loop authenticated readers with a fixed route mix (Customers:
// own active/history; Hosts: granted floor/report/history) and prints per-route and
// aggregate p50/p95/p99, counts and errors, excluding the warm-up.
//
// Local use only: run refuses any base URL that is not loopback, so it cannot be
// pointed at the public service or Cloud SQL-backed deployments.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	demoQueue = "10000000-0000-4000-8000-000000000001"
	demoHost  = "20000000-0000-4000-8000-000000000003"
)

type tokens struct {
	Customers []string `json:"customers"`
	Hosts     []string `json:"hosts"`
	Cookie    string   `json:"cookie"`
}

func uuid4() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func token() (string, string) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	t := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(t))
	return t, hex.EncodeToString(sum[:])
}

func prepare(customers, hosts, historyPer int, out, sqlPath string) {
	var sql strings.Builder
	tk := tokens{Cookie: "dineq_session"}
	sql.WriteString("BEGIN;\n")
	for i := 0; i < customers; i++ {
		id := uuid4()
		fmt.Fprintf(&sql, "INSERT INTO users(id,display_name,email,password_hash,role) VALUES ('%s','Load customer %d','load-c%d-%s@example.test','not-a-login-hash','CUSTOMER');\n", id, i, i, id[:8])
		t, h := token()
		tk.Customers = append(tk.Customers, t)
		fmt.Fprintf(&sql, "INSERT INTO sessions(id,user_id,token_hash,created_at,expires_at) VALUES ('%s','%s','%s',now(),now()+interval '2 hours');\n", uuid4(), id, h)
		// Synthetic terminal history: historyPer COMPLETED/CANCELLED tickets over 30 days.
		fmt.Fprintf(&sql, `INSERT INTO queue_entries(id,queue_id,customer_id,service_date,sequence_number,party_size,status,joined_at,is_ready,called_at,called_by,completed_at,completed_by)
SELECT gen_random_uuid(),'%s','%s',(ts AT TIME ZONE 'Asia/Bangkok')::date,%d+g,2,'COMPLETED',ts,true,ts+interval '5 min','%s',ts+interval '20 min','%s'
FROM generate_series(1,%d) g, LATERAL (SELECT now()-make_interval(mins => g*%d+%d) AS ts) t;
`, demoQueue, id, 10000+i*1000, demoHost, demoHost, historyPer, 30*24*60/historyPer, i)
	}
	for i := 0; i < hosts; i++ {
		t, h := token()
		tk.Hosts = append(tk.Hosts, t)
		fmt.Fprintf(&sql, "INSERT INTO sessions(id,user_id,token_hash,created_at,expires_at) VALUES ('%s','%s','%s',now(),now()+interval '2 hours');\n", uuid4(), demoHost, h)
	}
	sql.WriteString("COMMIT;\nANALYZE;\n")
	must(os.WriteFile(sqlPath, []byte(sql.String()), 0o600))
	data, _ := json.Marshal(tk)
	must(os.WriteFile(out, data, 0o600))
}

type sample struct {
	route string
	d     time.Duration
	ok    bool
}

// loopbackBase accepts only http(s)://127.0.0.1, ::1 or localhost origins.
func loopbackBase(base string) error {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return fmt.Errorf("base must be an http(s) origin without path, query or credentials")
	}
	host := u.Hostname()
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing non-loopback base %q: load tests are local only", host)
}

func run(base, tokenPath string, warmup, duration time.Duration) {
	must(loopbackBase(base))
	base = strings.TrimSuffix(base, "/")
	data, err := os.ReadFile(tokenPath)
	must(err)
	var tk tokens
	must(json.Unmarshal(data, &tk))
	now := time.Now().In(time.FixedZone("ICT", 7*3600))
	from, to := now.AddDate(0, 0, -29).Format("2006-01-02"), now.Format("2006-01-02")
	customerRoutes := []struct{ name, path string }{
		{"customer GET /me/queue-entries/active", "/api/v1/me/queue-entries/active"},
		{"customer GET /me/queue-entries/history", "/api/v1/me/queue-entries/history"},
	}
	hostRoutes := []struct{ name, path string }{
		{"host GET /host/queues/{q}/floor", "/api/v1/host/queues/" + demoQueue + "/floor"},
		{"host GET /host/queues/{q}/operations-report", "/api/v1/host/queues/" + demoQueue + "/operations-report?from=" + from + "&to=" + to},
		{"host GET /host/queues/{q}/history", "/api/v1/host/queues/" + demoQueue + "/history?from=" + from + "&to=" + to},
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}
	var mu sync.Mutex
	var samples []sample
	statusCounts := map[string]map[int]int{}
	start := time.Now()
	measureFrom := start.Add(warmup)
	end := measureFrom.Add(duration)
	var wg sync.WaitGroup
	worker := func(cookie string, routes []struct{ name, path string }, offset int) {
		defer wg.Done()
		for i := offset; time.Now().Before(end); i++ {
			r := routes[i%len(routes)]
			req, _ := http.NewRequest("GET", base+r.path, nil)
			req.Header.Set("Accept", "application/json")
			req.AddCookie(&http.Cookie{Name: tk.Cookie, Value: cookie})
			t0 := time.Now()
			res, err := client.Do(req)
			d := time.Since(t0)
			code := 0
			if err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
				code = res.StatusCode
			}
			if t0.After(measureFrom) {
				mu.Lock()
				samples = append(samples, sample{r.name, d, code == 200})
				if statusCounts[r.name] == nil {
					statusCounts[r.name] = map[int]int{}
				}
				statusCounts[r.name][code]++
				mu.Unlock()
			}
		}
	}
	for i, c := range tk.Customers {
		wg.Add(1)
		go worker(c, customerRoutes, i)
	}
	for i, h := range tk.Hosts {
		wg.Add(1)
		go worker(h, hostRoutes, i)
	}
	wg.Wait()
	report(samples, statusCounts, len(tk.Customers)+len(tk.Hosts), warmup, duration, base, from, to)
}

func pct(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	idx := int(float64(len(ds))*p+0.999999) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(ds) {
		idx = len(ds) - 1
	}
	return ds[idx]
}

func report(samples []sample, statusCounts map[string]map[int]int, users int, warmup, duration time.Duration, base, from, to string) {
	by := map[string][]time.Duration{}
	errs := map[string]int{}
	var all []time.Duration
	allErr := 0
	for _, s := range samples {
		by[s.route] = append(by[s.route], s.d)
		all = append(all, s.d)
		if !s.ok {
			errs[s.route]++
			allErr++
		}
	}
	names := make([]string, 0, len(by))
	for k := range by {
		names = append(names, k)
	}
	sort.Strings(names)
	fmt.Printf("G02 local load: %d concurrent closed-loop readers, warm-up %s (excluded), measured %s, base %s, report/history range %s..%s\n", users, warmup, duration, base, from, to)
	fmt.Printf("%-48s %8s %7s %9s %9s %9s %9s  %s\n", "route", "requests", "errors", "p50 ms", "p95 ms", "p99 ms", "max ms", "statuses")
	line := func(name string, ds []time.Duration, e int, statuses string) {
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }
		fmt.Printf("%-48s %8d %7d %9s %9s %9s %9s  %s\n", name, len(ds), e, ms(pct(ds, .5)), ms(pct(ds, .95)), ms(pct(ds, .99)), ms(ds[len(ds)-1]), statuses)
	}
	for _, n := range names {
		var st []string
		for code, c := range statusCounts[n] {
			st = append(st, fmt.Sprintf("%d:%d", code, c))
		}
		sort.Strings(st)
		line(n, by[n], errs[n], strings.Join(st, " "))
	}
	line("ALL ROUTES", all, allErr, "")
	fmt.Printf("throughput %.1f req/s; error rate %.3f%%\n", float64(len(all))/duration.Seconds(), 100*float64(allErr)/float64(max(1, len(all))))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	if len(os.Args) < 2 {
		must(fmt.Errorf("usage: loadgen prepare|run"))
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	customers := fs.Int("customers", 12, "customer readers")
	hosts := fs.Int("hosts", 8, "host readers")
	history := fs.Int("history", 300, "terminal tickets per customer")
	out := fs.String("tokens", "tokens.json", "token file")
	sqlPath := fs.String("sql", "setup.sql", "setup SQL")
	base := fs.String("base", "http://127.0.0.1:18087", "API base URL (loopback only)")
	warmup := fs.Duration("warmup", 30*time.Second, "warm-up")
	duration := fs.Duration("duration", 5*time.Minute, "measured duration")
	must(fs.Parse(os.Args[2:]))
	switch os.Args[1] {
	case "prepare":
		prepare(*customers, *hosts, *history, *out, *sqlPath)
	case "run":
		run(*base, *out, *warmup, *duration)
	default:
		must(fmt.Errorf("unknown command"))
	}
}
