package queue

import "testing"

func TestCustomerPositionReasons(t *testing.T) {
	for _, tc := range []struct {
		status, mode string
		ready        bool
		reason       string
		ranked       bool
	}{
		{"WAITING", "MANUAL", true, "READY_ORDER", true},
		{"WAITING", "MANUAL", false, "NOT_READY", false},
		{"WAITING", "SEATING", true, "TABLE_DEPENDENT", false},
		{"CALLED", "MANUAL", true, "NOT_WAITING", false},
		{"COMPLETED", "SEATING", true, "NOT_WAITING", false},
	} {
		ticket := ticketFromRow(entryDetail{Status: tc.status, OperationsMode: tc.mode, IsReady: tc.ready, Position: 3})
		if ticket.PositionReason != tc.reason || (ticket.Position != nil) != tc.ranked {
			t.Fatalf("%+v: %+v", tc, ticket)
		}
		if tc.ranked && *ticket.Position != 3 {
			t.Fatal("wrong rank")
		}
		if ticket.Estimate.Available || ticket.Estimate.Minutes != nil || ticket.Estimate.Reason != "INSUFFICIENT_DATA" {
			t.Fatal("invented ETA")
		}
	}
}
