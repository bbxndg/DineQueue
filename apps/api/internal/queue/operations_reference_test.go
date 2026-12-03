package queue

// The previous Go implementation is retained only as a test oracle for the SQL
// aggregation. Production returns fixed-size totals and never loads these rows.
import (
	"encoding/json"
	"time"
)

type operationTicket struct {
	Status   string
	JoinedAt time.Time
	CalledAt *time.Time
}
type operationAssignment struct {
	HeldAt                                           time.Time
	SeatedAt, ClosedAt, CleaningStartedAt, CleanedAt *time.Time
	MemberCount                                      int
}
type configurationTable struct {
	TableID   string `json:"tableId"`
	ZoneID    string `json:"zoneId"`
	InService bool   `json:"inService"`
}
type configurationSnapshot struct {
	EffectiveAt time.Time
	Tables      string
}

func (d *DurationMetric) add(start, end *time.Time) {
	if start == nil || end == nil || end.Before(*start) {
		d.ExcludedCount++
		return
	}
	total := end.Sub(*start).Seconds()
	if d.MeanSeconds != nil {
		total += *d.MeanSeconds * float64(d.SampleCount)
	}
	d.SampleCount++
	mean := total / float64(d.SampleCount)
	d.MeanSeconds = &mean
}

func within(at *time.Time, start, end time.Time) bool {
	return at != nil && !at.Before(start) && at.Before(end)
}
func overlapSeconds(start, end, from, to time.Time) float64 {
	if start.Before(from) {
		start = from
	}
	if end.After(to) {
		end = to
	}
	if !end.After(start) {
		return 0
	}
	return end.Sub(start).Seconds()
}

func summarizeOperations(tickets []operationTicket, groups []operationAssignment, start, end, now time.Time) (OperationCounts, OperationMetrics) {
	var c OperationCounts
	var m OperationMetrics
	for _, t := range tickets {
		switch t.Status {
		case "COMPLETED":
			c.Completed++
		case "CANCELLED":
			c.Cancelled++
		case "NO_SHOW":
			c.NoShow++
		}
		m.WaitSeconds.add(&t.JoinedAt, t.CalledAt)
		if t.CalledAt != nil && (t.Status == "COMPLETED" || t.Status == "CANCELLED" || t.Status == "NO_SHOW") {
			m.NoShowRate.Denominator++
			if t.Status == "NO_SHOW" {
				m.NoShowRate.Numerator++
			}
		}
	}
	if m.NoShowRate.Denominator > 0 {
		rate := float64(m.NoShowRate.Numerator) / float64(m.NoShowRate.Denominator)
		m.NoShowRate.Value = &rate
	}
	for _, a := range groups {
		if within(a.SeatedAt, start, end) {
			c.SeatedGroups++
			m.HoldToSeatSeconds.add(&a.HeldAt, a.SeatedAt)
		} else if a.SeatedAt == nil && within(&a.HeldAt, start, end) {
			m.HoldToSeatSeconds.ExcludedCount++
		}
		if within(a.ClosedAt, start, end) {
			c.ClosedGroups++
			m.DiningSeconds.add(a.SeatedAt, a.ClosedAt)
		} else if a.ClosedAt == nil && within(a.SeatedAt, start, end) {
			m.DiningSeconds.ExcludedCount++
		}
		if within(a.CleanedAt, start, end) {
			m.CleaningSeconds.add(a.CleaningStartedAt, a.CleanedAt)
			m.TurnoverSeconds.add(a.ClosedAt, a.CleanedAt)
		} else if a.CleanedAt == nil {
			if within(a.CleaningStartedAt, start, end) {
				m.CleaningSeconds.ExcludedCount++
			}
			if within(a.ClosedAt, start, end) {
				m.TurnoverSeconds.ExcludedCount++
			}
		}
		if a.SeatedAt != nil {
			finish := now
			if a.ClosedAt != nil && a.ClosedAt.Before(finish) {
				finish = *a.ClosedAt
			}
			m.OccupiedTableSeconds += overlapSeconds(*a.SeatedAt, finish, start, end) * float64(a.MemberCount)
		}
	}
	return c, m
}

// Each snapshot describes the whole inventory until the next accepted edit.
func configurationDenominator(rows []configurationSnapshot, start, end time.Time, zoneID string) (float64, bool, error) {
	if len(rows) == 0 || rows[0].EffectiveAt.After(start) {
		return 0, false, nil
	}
	total := 0.0
	for i, row := range rows {
		until := end
		if i+1 < len(rows) {
			until = rows[i+1].EffectiveAt
		}
		seconds := overlapSeconds(row.EffectiveAt, until, start, end)
		if seconds == 0 {
			continue
		}
		var tables []configurationTable
		if err := json.Unmarshal([]byte(row.Tables), &tables); err != nil {
			return 0, false, err
		}
		for _, table := range tables {
			if table.InService && (zoneID == "" || table.ZoneID == zoneID) {
				total += seconds
			}
		}
	}
	return total, true, nil
}
