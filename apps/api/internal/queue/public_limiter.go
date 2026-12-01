package queue

import (
	"strconv"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
)

// publicLimiter bounds unauthenticated public reads per client IP (review #78).
// A kiosk polls once every 5 s (12/min), so 120/min leaves wide headroom while
// stopping a single client from looping on the database or enumerating slugs.
// Mirrors auth's loginLimiter: fixed one-minute windows, bounded memory, and
// fail-closed when the table is full.
type publicLimiter struct {
	mu      sync.Mutex
	entries map[string]publicWindow
	limit   int
	window  time.Duration
	now     func() time.Time
}

type publicWindow struct {
	count int
	until time.Time
}

const (
	publicReadsPerMinute = 120
	publicLimiterMaxIPs  = 10000
)

func newPublicLimiter() *publicLimiter {
	return &publicLimiter{entries: map[string]publicWindow{}, limit: publicReadsPerMinute, window: time.Minute, now: time.Now}
}

// allow reports whether the request may proceed and, if not, the seconds to wait.
func (l *publicLimiter) allow(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	current, ok := l.entries[ip]
	if !ok || !now.Before(current.until) {
		for key, value := range l.entries {
			if !now.Before(value.until) {
				delete(l.entries, key)
			}
		}
		if len(l.entries) >= publicLimiterMaxIPs {
			return false, int(l.window / time.Second)
		}
		current = publicWindow{until: now.Add(l.window)}
	}
	if current.count >= l.limit {
		wait := int(current.until.Sub(now)/time.Second) + 1
		return false, wait
	}
	current.count++
	l.entries[ip] = current
	return true, 0
}

func (l *publicLimiter) middleware(c fiber.Ctx) error {
	if ok, wait := l.allow(c.IP()); !ok {
		c.Set("Retry-After", strconv.Itoa(wait))
		c.Set("Cache-Control", "no-store")
		return failure(c, 429, "RATE_LIMITED", "Too many requests. Please try again shortly.")
	}
	return c.Next()
}
