package main

import (
	"testing"
	"time"
)

func TestLoopbackBaseOnly(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:18087", "http://localhost:3107", "http://[::1]:18087/", "https://127.0.0.1"} {
		if err := loopbackBase(ok); err != nil {
			t.Fatalf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"https://dinequeue.example.test", "http://10.0.0.5:18087", "http://127.0.0.1.example.test", "http://user:pw@127.0.0.1", "http://127.0.0.1/api", "ftp://127.0.0.1", "not a url"} {
		if loopbackBase(bad) == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}

func TestPercentileNearestRank(t *testing.T) {
	ds := make([]time.Duration, 100)
	for i := range ds {
		ds[i] = time.Duration(i+1) * time.Millisecond
	}
	if p := pct(ds, .95); p != 95*time.Millisecond {
		t.Fatalf("p95 %v", p)
	}
	if p := pct(ds, .5); p != 50*time.Millisecond {
		t.Fatalf("p50 %v", p)
	}
	if pct(nil, .95) != 0 || pct(ds[:1], .99) != time.Millisecond {
		t.Fatal("edge cases")
	}
}

func TestTokenIsHashedForStorage(t *testing.T) {
	raw, hash := token()
	if len(raw) < 40 || len(hash) != 64 || raw == hash {
		t.Fatalf("token %q hash %q", raw, hash)
	}
}
