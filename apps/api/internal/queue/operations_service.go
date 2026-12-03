package queue

import (
	"context"
	"database/sql"
	"dinequeue.local/api/internal/auth"
	"gorm.io/gorm"
	"time"
)

type OperationHistoryItem struct {
	ReasonCode *string   `json:"reasonCode,omitempty"`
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
		report.Counts, report.Metrics, report.Coverage, err = r.operationReportTotals(ctx, id, q, scope)
		if err != nil {
			return err
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return report, err
}
