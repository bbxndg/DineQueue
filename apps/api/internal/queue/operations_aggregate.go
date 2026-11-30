package queue

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
)

//go:embed operations_report.sql
var operationsReportSQL string

// The query returns one fixed-size totals row regardless of ticket/member volume.
// It runs on the caller's authorized, read-only REPEATABLE READ transaction.
func (r *Repository) operationReportTotals(ctx context.Context, id string, q operationQuery, scope operationScope) (OperationCounts, OperationMetrics, OperationCoverage, error) {
	var row struct{ Result string }
	var out struct {
		Counts   OperationCounts   `json:"counts"`
		Metrics  OperationMetrics  `json:"metrics"`
		Coverage OperationCoverage `json:"coverage"`
	}
	end := scope.End
	if scope.GeneratedAt.Before(end) {
		end = scope.GeneratedAt
	}
	result := r.db.WithContext(ctx).Raw(operationsReportSQL,
		sql.Named("queue", id), sql.Named("restaurant", scope.RestaurantID), sql.Named("zone", q.ZoneID),
		sql.Named("from", q.From), sql.Named("to", q.To), sql.Named("start", scope.Start), sql.Named("end", end), sql.Named("now", scope.GeneratedAt),
	).Scan(&row)
	if result.Error != nil {
		return out.Counts, out.Metrics, out.Coverage, result.Error
	}
	if result.RowsAffected != 1 {
		return out.Counts, out.Metrics, out.Coverage, errors.New("operations aggregate returned no totals")
	}
	err := json.Unmarshal([]byte(row.Result), &out)
	return out.Counts, out.Metrics, out.Coverage, err
}
