package queue

import (
	"testing"
	"time"
)

func TestS3OperationDatesAndCursor(t *testing.T) {
	for _, tc := range []struct {
		from, to, zone string
		hours          float64
	}{
		{"2026-03-08", "2026-03-08", "America/New_York", 23},
		{"2026-11-01", "2026-11-01", "America/New_York", 25},
		{"2026-01-01", "2026-01-31", "Asia/Bangkok", 31 * 24},
	} {
		from, to, err := operationWindow(operationQuery{From: tc.from, To: tc.to}, tc.zone)
		if err != nil || to.Sub(from).Hours() != tc.hours {
			t.Fatalf("%+v %v %v %v", tc, from, to, err)
		}
	}
	for _, pairs := range [][][2]string{
		{{"from", "2026-01-01"}, {"to", "2026-02-01"}},
		{{"from", "2026-02-30"}, {"to", "2026-03-01"}},
		{{"from", "2026-01-02"}, {"to", "2026-01-01"}},
		{{"from", "2026-01-01"}, {"to", "2026-01-01"}, {"from", "2026-01-01"}},
		{{"from", "2026-01-01"}, {"to", "2026-01-01"}, {"ownerId", "x"}},
	} {
		if _, err := parseOperationQuery(pairs, true); err == nil {
			t.Fatalf("accepted invalid filter: %v", pairs)
		}
	}
	q := operationQuery{From: "2026-01-01", To: "2026-01-02", Limit: 1}
	item := OperationHistoryItem{EventKey: "EVENT:10000000-0000-4000-8000-000000000001", OccurredAt: time.Date(2026, 1, 1, 3, 4, 5, 123456000, time.UTC)}
	cursor := encodeOperationCursor(item, "10000000-0000-4000-8000-000000000002", q)
	if _, err := decodeOperationCursor(cursor, "10000000-0000-4000-8000-000000000002", q); err != nil {
		t.Fatal(err)
	}
	changed := q
	changed.To = "2026-01-03"
	if _, err := decodeOperationCursor(cursor, "10000000-0000-4000-8000-000000000002", changed); err == nil {
		t.Fatal("cursor changed filters")
	}
	if _, err := decodeOperationCursor(cursor, "10000000-0000-4000-8000-000000000003", q); err == nil {
		t.Fatal("cursor changed queue")
	}
}

func TestS3OperationsReconciliationAndCoverage(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(1200 * time.Second)
	called1 := start.Add(120 * time.Second)
	called2 := start.Add(240 * time.Second)
	closed := start.Add(600 * time.Second)
	cleaning := start.Add(960 * time.Second)
	cleaned := end
	counts, metrics := summarizeOperations([]operationTicket{
		{Status: "COMPLETED", JoinedAt: start, CalledAt: &called1},
		{Status: "COMPLETED", JoinedAt: start, CalledAt: &called2},
		{Status: "CANCELLED", JoinedAt: start},
	}, []operationAssignment{{HeldAt: start, SeatedAt: &start, ClosedAt: &closed, CleaningStartedAt: &cleaning, CleanedAt: &cleaned, MemberCount: 2}}, start, end.Add(time.Microsecond), end)
	if counts.Completed != 2 || counts.Cancelled != 1 || counts.SeatedGroups != 1 || counts.ClosedGroups != 1 {
		t.Fatalf("counts %+v", counts)
	}
	if metrics.WaitSeconds.MeanSeconds == nil || *metrics.WaitSeconds.MeanSeconds != 180 || metrics.WaitSeconds.SampleCount != 2 || metrics.WaitSeconds.ExcludedCount != 1 {
		t.Fatalf("wait %+v", metrics.WaitSeconds)
	}
	if metrics.OccupiedTableSeconds != 1200 || *metrics.CleaningSeconds.MeanSeconds != 240 || *metrics.TurnoverSeconds.MeanSeconds != 600 {
		t.Fatalf("metrics %+v", metrics)
	}
	snapshots := []configurationSnapshot{{EffectiveAt: start, Tables: `[{"tableId":"one","zoneId":"z","inService":true},{"tableId":"two","zoneId":"z","inService":true}]`}}
	denominator, complete, err := configurationDenominator(snapshots, start, end, "z")
	if err != nil || !complete || denominator != 2400 || metrics.OccupiedTableSeconds/denominator != 0.5 {
		t.Fatalf("denominator %f %v %v", denominator, complete, err)
	}
	if _, complete, _ := configurationDenominator(snapshots, start.Add(-time.Second), end, "z"); complete {
		t.Fatal("invented historical coverage")
	}
	// Occupancy is clipped to both local interval bounds and generation time.
	beforeStart := start.Add(-time.Hour)
	afterEnd := end.Add(time.Hour)
	_, spanning := summarizeOperations(nil, []operationAssignment{
		{HeldAt: beforeStart, SeatedAt: &beforeStart, ClosedAt: &afterEnd, MemberCount: 2},
		{HeldAt: start, MemberCount: 3}, // HELD is never occupied.
	}, start, end, start.Add(600*time.Second))
	if spanning.OccupiedTableSeconds != 1200 {
		t.Fatalf("clipped occupancy %v", spanning.OccupiedTableSeconds)
	}
	// Configuration changes split the denominator; out-of-service time is omitted.
	changes := []configurationSnapshot{snapshots[0], {EffectiveAt: start.Add(600 * time.Second), Tables: `[]`}}
	if got, complete, err := configurationDenominator(changes, start, end, "z"); err != nil || !complete || got != 1200 {
		t.Fatalf("configuration transition %v %v %v", got, complete, err)
	}
	var d DurationMetric
	d.add(nil, nil)
	d.add(&end, &start)
	if d.MeanSeconds != nil || d.ExcludedCount != 2 {
		t.Fatal("invalid duration pairs included")
	}
	_, empty := summarizeOperations(nil, nil, start, end, end)
	if empty.NoShowRate.Value != nil || empty.WaitSeconds.MeanSeconds != nil {
		t.Fatal("zero denominator must be null")
	}
}
