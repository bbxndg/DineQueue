//go:build integration

package queue

import (
	"context"
	"database/sql"
)

func (r *Repository) referenceOperationReportRows(ctx context.Context, id string, q operationQuery, s operationScope) ([]operationTicket, []operationAssignment, error) {
	var tickets []operationTicket
	err := r.db.WithContext(ctx).Raw(`SELECT e.status,e.joined_at,e.called_at FROM queue_entries e
 WHERE e.queue_id=? AND e.service_date BETWEEN ?::date AND ?::date
 AND (?='' OR EXISTS(SELECT 1 FROM seating_assignments a WHERE a.entry_id=e.id AND a.queue_id=e.queue_id AND a.zone_id=NULLIF(?,'')::uuid))`, id, q.From, q.To, q.ZoneID, q.ZoneID).Scan(&tickets).Error
	if err != nil {
		return nil, nil, err
	}
	var assignments []operationAssignment
	err = r.db.WithContext(ctx).Raw(`SELECT a.held_at,a.seated_at,a.closed_at,a.cleaning_started_at,a.cleaned_at,
 (SELECT count(*) FROM seating_assignment_tables m WHERE m.assignment_id=a.id) AS member_count
 FROM seating_assignments a WHERE a.queue_id=@queue AND (@zone = '' OR a.zone_id=NULLIF(@zone,'')::uuid)
 AND ((a.held_at>=@start AND a.held_at<@end) OR (a.seated_at<@end AND COALESCE(a.closed_at,@now)>@start)
 OR (a.closed_at>=@start AND a.closed_at<@end) OR (a.cleaning_started_at>=@start AND a.cleaning_started_at<@end) OR (a.cleaned_at>=@start AND a.cleaned_at<@end))`,
		sql.Named("queue", id), sql.Named("zone", q.ZoneID), sql.Named("start", s.Start), sql.Named("end", s.End), sql.Named("now", s.GeneratedAt)).Scan(&assignments).Error
	return tickets, assignments, err
}
