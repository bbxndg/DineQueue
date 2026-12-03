package queue

import (
	"context"
	"database/sql"
	"dinequeue.local/api/internal/auth"
	"encoding/json"
	"time"
)

type operationScope struct {
	RestaurantID, Timezone  string
	Start, End, GeneratedAt time.Time
}

func (r *Repository) operationScope(ctx context.Context, u auth.User, id string, q operationQuery) (operationScope, error) {
	var scope operationScope
	if err := authorizeHost(ctx, r, u, id); err != nil {
		return scope, err
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT q.restaurant_id,r.timezone FROM service_queues q JOIN restaurants r ON r.id=q.restaurant_id WHERE q.id=?`, id).Scan(&scope).Error; err != nil {
		return scope, err
	}
	var err error
	scope.Start, scope.End, err = operationWindow(q, scope.Timezone)
	if err != nil {
		return scope, err
	}
	if q.ZoneID != "" {
		var found int64
		if err := r.db.Raw("SELECT count(*) FROM floor_zones WHERE id=? AND restaurant_id=?", q.ZoneID, scope.RestaurantID).Scan(&found).Error; err != nil {
			return scope, err
		}
		if found != 1 {
			return scope, ErrNotFound
		}
	}
	if err := r.db.Raw("SELECT transaction_timestamp()").Scan(&scope.GeneratedAt).Error; err != nil {
		return scope, err
	}
	return scope, nil
}

func (r *Repository) operationHistory(ctx context.Context, id string, q operationQuery, s operationScope) ([]OperationHistoryItem, error) {
	at := s.End
	key := ""
	if q.Cursor != "" {
		c, err := decodeOperationCursor(q.Cursor, id, q)
		if err != nil {
			return nil, err
		}
		at, _ = time.Parse(historyCursorLayout, c.At)
		key = c.Key
	}
	var rows []struct {
		EventKey, TicketCode, Action, Origin, TableCodes string
		ReasonCode                                       *string
		PartySize                                        int
		OccurredAt                                       time.Time
	}
	err := r.db.WithContext(ctx).Raw(`SELECT * FROM (
 SELECT 'EVENT:'||ev.id::text AS event_key, sq.ticket_prefix||'-'||lpad(e.sequence_number::text,GREATEST(3,length(e.sequence_number::text)),'0') AS ticket_code,
 e.party_size,ev.action,ev.occurred_at,'EVENT' AS origin, CASE WHEN ev.action='HOST_CANCEL' THEN ev.metadata->>'reasonCode' ELSE NULL END AS reason_code,
 COALESCE((SELECT jsonb_agg(m.table_code_snapshot ORDER BY m.table_code_snapshot) FROM seating_assignment_tables m
 WHERE m.assignment_id=ev.assignment_id),'[]'::jsonb)::text AS table_codes
 FROM operation_events ev JOIN queue_entries e ON e.id=ev.entry_id AND e.queue_id=ev.queue_id
 JOIN service_queues sq ON sq.id=ev.queue_id
 WHERE ev.queue_id=@queue AND ev.occurred_at>=@start AND ev.occurred_at<@end
 AND (@zone = '' OR EXISTS(SELECT 1 FROM seating_assignments a WHERE a.id=ev.assignment_id AND a.queue_id=ev.queue_id AND a.zone_id=NULLIF(@zone,'')::uuid))
 UNION ALL
 SELECT 'LEGACY_TICKET:'||e.id::text,sq.ticket_prefix||'-'||lpad(e.sequence_number::text,GREATEST(3,length(e.sequence_number::text)),'0'),
 e.party_size,e.status,e.joined_at,'LEGACY_TICKET',NULL::text,'[]'
 FROM queue_entries e JOIN service_queues sq ON sq.id=e.queue_id
 WHERE e.queue_id=@queue AND @zone = '' AND e.status IN ('COMPLETED','CANCELLED','NO_SHOW')
 AND e.joined_at>=@start AND e.joined_at<@end
 AND NOT EXISTS(SELECT 1 FROM operation_events ev WHERE ev.queue_id=e.queue_id AND ev.entry_id=e.id)
 ) h WHERE (@key = '' OR (h.occurred_at,h.event_key)<(@at,@key))
 ORDER BY h.occurred_at DESC,h.event_key DESC LIMIT @limit`,
		sql.Named("queue", id), sql.Named("zone", q.ZoneID), sql.Named("start", s.Start), sql.Named("end", s.End), sql.Named("key", key), sql.Named("at", at), sql.Named("limit", q.Limit+1)).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]OperationHistoryItem, 0, len(rows))
	for _, row := range rows {
		item := OperationHistoryItem{ReasonCode: row.ReasonCode, EventKey: row.EventKey, TicketCode: row.TicketCode, PartySize: row.PartySize, Action: row.Action, OccurredAt: row.OccurredAt.UTC(), Origin: row.Origin, TableCodes: []string{}}
		if err := json.Unmarshal([]byte(row.TableCodes), &item.TableCodes); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}
