package queue

import (
	"context"
	"time"
)

func (r *Repository) hasLiveSeatingForEntry(ctx context.Context, q, id string) (bool, error) {
	var active bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM seating_assignments WHERE queue_id=? AND entry_id=? AND (status IN ('HELD','ACTIVE') OR (status='CLOSED' AND turnover_phase<>'CLEANED')))`, q, id).Scan(&active).Error
	return active, err
}

func (r *Repository) markHostCancelled(ctx context.Context, q, id, actor, reason string, at time.Time) error {
	return checked(r.db.WithContext(ctx).Exec(`UPDATE queue_entries SET status='CANCELLED',cancelled_at=?,cancelled_by=?,cancel_reason=?,version=version+1 WHERE id=? AND queue_id=? AND status='WAITING'`, at, actor, reason, id, q), 1)
}
