package queue

import (
	"testing"
	"time"
)

func TestPublicLimiterWindowAndFailClosed(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	l := newPublicLimiter()
	l.now = func() time.Time { return now }
	for i := 0; i < publicReadsPerMinute; i++ {
		if ok, _ := l.allow("198.51.100.1"); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	ok, wait := l.allow("198.51.100.1")
	if ok || wait < 1 || wait > 61 {
		t.Fatalf("over limit ok=%v wait=%d", ok, wait)
	}
	if ok, _ := l.allow("198.51.100.2"); !ok {
		t.Fatal("another IP must have its own window")
	}
	now = now.Add(time.Minute)
	if ok, _ := l.allow("198.51.100.1"); !ok {
		t.Fatal("a new window must allow again")
	}
	// Bounded memory: a full table refuses new IPs instead of growing.
	full := newPublicLimiter()
	full.now = func() time.Time { return now }
	for i := 0; i < publicLimiterMaxIPs; i++ {
		full.entries[string(rune(i))+"x"] = publicWindow{count: 1, until: now.Add(time.Minute)}
	}
	if ok, _ := full.allow("203.0.113.9"); ok {
		t.Fatal("full limiter must fail closed")
	}
}
