package queue

import (
	"context"
	"database/sql"
	"dinequeue.local/api/internal/auth"
	"encoding/json"
	"gorm.io/gorm"
	"time"
)

type OperationHistoryItem struct {
	EventKey   string    `json:"eventKey"`
	TicketCode string    `json:"ticketCode"`
	PartySize  int       `json:"partySize"`
	Action     string    `json:"action"`
	OccurredAt time.Time `json:"occurredAt"`
	TableCodes []string  `json:"tableCodes"`
	Origin     string    `json:"origin"`
}
type OperationHistoryPage struct {
	Items              []OperationHistoryItem `json:"items"`
	NextCursor         *string                `json:"nextCursor"`
	Timezone           string                 `json:"timezone"`
	From               string                 `json:"from"`
	To                 string                 `json:"to"`
	ExcludesUnassigned bool                   `json:"excludesUnassigned"`
}
type DurationMetric struct {
	MeanSeconds   *float64 `json:"meanSeconds"`
	SampleCount   int      `json:"sampleCount"`
	ExcludedCount int      `json:"excludedCount"`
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

type RateMetric struct {
	Value       *float64 `json:"value"`
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
}
type OperationCounts struct {
	Completed    int   `json:"completed"`
	Cancelled    int   `json:"cancelled"`
	NoShow       int   `json:"noShow"`
	SeatedGroups int   `json:"seatedGroups"`
	ClosedGroups int   `json:"closedGroups"`
	WaitingCount int64 `json:"waitingCount"`
}
type OperationMetrics struct {
	WaitSeconds          DurationMetric `json:"waitSeconds"`
	HoldToSeatSeconds    DurationMetric `json:"holdToSeatSeconds"`
	DiningSeconds        DurationMetric `json:"diningSeconds"`
	CleaningSeconds      DurationMetric `json:"cleaningSeconds"`
	TurnoverSeconds      DurationMetric `json:"turnoverSeconds"`
	NoShowRate           RateMetric     `json:"noShowRate"`
	OccupiedTableSeconds float64        `json:"occupiedTableSeconds"`
	Utilization          *float64       `json:"utilization"`
}
type OperationCoverage struct {
	Complete                  bool     `json:"complete"`
	Reason                    *string  `json:"reason"`
	InServiceTableSeconds     *float64 `json:"inServiceTableSeconds"`
	ExcludedUnassignedTickets int64    `json:"excludedUnassignedTickets"`
}
type OperationsReport struct {
	QueueID     string            `json:"queueId"`
	Timezone    string            `json:"timezone"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	ZoneID      *string           `json:"zoneId"`
	GeneratedAt time.Time         `json:"generatedAt"`
	Counts      OperationCounts   `json:"counts"`
	Metrics     OperationMetrics  `json:"metrics"`
	Coverage    OperationCoverage `json:"coverage"`
}

func (s *Service) OperationsHistory(ctx context.Context, u auth.User, id string, q operationQuery) (OperationHistoryPage, error) {
	page := OperationHistoryPage{Items: []OperationHistoryItem{}, From: q.From, To: q.To, ExcludesUnassigned: q.ZoneID != ""}
	err := s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		scope, err := r.operationScope(ctx, u, id, q)
		if err != nil {
			return err
		}
		rows, err := r.operationHistory(ctx, id, q, scope)
		if err != nil {
			return err
		}
		page.Timezone = scope.Timezone
		if len(rows) > q.Limit {
			rows = rows[:q.Limit]
			next := encodeOperationCursor(rows[len(rows)-1], id, q)
			page.NextCursor = &next
		}
		page.Items = rows
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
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

func (s *Service) OperationsReport(ctx context.Context, u auth.User, id string, q operationQuery) (OperationsReport, error) {
	report := OperationsReport{QueueID: id, From: q.From, To: q.To}
	if q.ZoneID != "" {
		report.ZoneID = &q.ZoneID
	}
	err := s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		scope, err := r.operationScope(ctx, u, id, q)
		if err != nil {
			return err
		}
		report.Timezone = scope.Timezone
		report.GeneratedAt = scope.GeneratedAt.UTC()
		tickets, groups, err := r.operationReportRows(ctx, id, q, scope)
		if err != nil {
			return err
		}
		end := scope.End
		if scope.GeneratedAt.Before(end) {
			end = scope.GeneratedAt
		}
		report.Counts, report.Metrics = summarizeOperations(tickets, groups, scope.Start, end, scope.GeneratedAt)
		if err := tx.Raw(`SELECT count(*) FROM queue_entries e WHERE queue_id=? AND status='WAITING'
   AND (?='' OR EXISTS(SELECT 1 FROM seating_assignments a WHERE a.entry_id=e.id AND a.queue_id=e.queue_id AND a.zone_id=NULLIF(?,'')::uuid))`, id, q.ZoneID, q.ZoneID).Scan(&report.Counts.WaitingCount).Error; err != nil {
			return err
		}
		if q.ZoneID != "" {
			if err := tx.Raw(`SELECT count(*) FROM queue_entries e WHERE queue_id=? AND service_date BETWEEN ?::date AND ?::date
   AND NOT EXISTS(SELECT 1 FROM seating_assignments a WHERE a.entry_id=e.id AND a.queue_id=e.queue_id)`, id, q.From, q.To).Scan(&report.Coverage.ExcludedUnassignedTickets).Error; err != nil {
				return err
			}
		}
		var snapshots []configurationSnapshot
		if err := tx.Raw(`SELECT effective_at,tables::text FROM floor_configuration_snapshots WHERE restaurant_id=? AND effective_at<=?
 AND (effective_at>? OR id=(SELECT id FROM floor_configuration_snapshots
 WHERE restaurant_id=? AND effective_at<=? ORDER BY effective_at DESC,id DESC LIMIT 1))
 ORDER BY effective_at,id`, scope.RestaurantID, end, scope.Start, scope.RestaurantID, scope.Start).Scan(&snapshots).Error; err != nil {
			return err
		}
		denominator, complete, err := configurationDenominator(snapshots, scope.Start, end, q.ZoneID)
		if err != nil {
			return err
		}
		report.Coverage.Complete = complete
		reason := "HISTORICAL_CONFIGURATION_UNAVAILABLE"
		if complete {
			var queues int64
			if err := tx.Raw("SELECT count(*) FROM service_queues WHERE restaurant_id=?", scope.RestaurantID).Scan(&queues).Error; err != nil {
				return err
			}
			switch {
			case queues > 1:
				reason = "SHARED_FLOOR_DENOMINATOR_UNDEFINED"
			case denominator <= 0:
				reason = "NO_IN_SERVICE_TIME"
				report.Coverage.InServiceTableSeconds = &denominator
			default:
				report.Coverage.InServiceTableSeconds = &denominator
				value := report.Metrics.OccupiedTableSeconds / denominator
				report.Metrics.Utilization = &value
				return nil
			}
		}
		report.Coverage.Reason = &reason
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return report, err
}
