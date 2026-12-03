-- Keep service-date tickets separate from event-time assignment cohorts. Each
-- assignment occurs once here; table membership only supplies an occupancy count.
WITH tickets AS (
 SELECT e.status,e.joined_at,e.called_at
 FROM queue_entries e
 WHERE e.queue_id = @queue AND e.service_date BETWEEN CAST(@from AS date) AND CAST(@to AS date)
 AND (@zone = '' OR EXISTS (SELECT 1 FROM seating_assignments a
   WHERE a.entry_id=e.id AND a.queue_id=e.queue_id AND a.zone_id=CAST(NULLIF(@zone, '') AS uuid)))
), assignments AS (
 SELECT a.held_at,a.seated_at,a.closed_at,a.cleaning_started_at,a.cleaned_at,
   (SELECT count(*) FROM seating_assignment_tables m WHERE m.assignment_id=a.id) AS member_count
 FROM seating_assignments a
 WHERE a.queue_id = @queue AND (@zone = '' OR a.zone_id=CAST(NULLIF(@zone, '') AS uuid))
 AND ((a.held_at >= @start AND a.held_at < @end)
   OR (a.seated_at < @end AND COALESCE(a.closed_at, @now) > @start)
   OR (a.closed_at >= @start AND a.closed_at < @end)
   OR (a.cleaning_started_at >= @start AND a.cleaning_started_at < @end)
   OR (a.cleaned_at >= @start AND a.cleaned_at < @end))
), ticket_totals AS (
 SELECT count(*) FILTER (WHERE status='COMPLETED') AS completed,
   count(*) FILTER (WHERE status='CANCELLED') AS cancelled,
   count(*) FILTER (WHERE status='NO_SHOW') AS no_show,
   count(*) FILTER (WHERE called_at IS NOT NULL AND status='NO_SHOW') AS numerator,
   count(*) FILTER (WHERE called_at IS NOT NULL AND status IN ('COMPLETED','CANCELLED','NO_SHOW')) AS denominator
 FROM tickets
), group_totals AS (
 SELECT count(*) FILTER (WHERE seated_at >= @start AND seated_at < @end) AS seated,
   count(*) FILTER (WHERE closed_at >= @start AND closed_at < @end) AS closed,
   COALESCE(sum(CASE WHEN seated_at IS NOT NULL THEN
     GREATEST(0,extract(epoch FROM LEAST(COALESCE(closed_at, @now), @now, @end)-GREATEST(seated_at, @start))) * member_count
     ELSE 0 END),0) AS occupied
 FROM assignments
), durations AS (
 SELECT 'waitSeconds' AS metric,joined_at AS started_at,called_at AS ended_at FROM tickets
 UNION ALL
 SELECT d.metric,d.started_at,d.ended_at FROM assignments a
 CROSS JOIN LATERAL (VALUES
   ('holdToSeatSeconds',held_at,seated_at,
     (seated_at >= @start AND seated_at < @end) OR (seated_at IS NULL AND held_at >= @start AND held_at < @end)),
   ('diningSeconds',seated_at,closed_at,
     (closed_at >= @start AND closed_at < @end) OR (closed_at IS NULL AND seated_at >= @start AND seated_at < @end)),
   ('cleaningSeconds',cleaning_started_at,cleaned_at,
     (cleaned_at >= @start AND cleaned_at < @end) OR (cleaned_at IS NULL AND cleaning_started_at >= @start AND cleaning_started_at < @end)),
   ('turnoverSeconds',closed_at,cleaned_at,
     (cleaned_at >= @start AND cleaned_at < @end) OR (cleaned_at IS NULL AND closed_at >= @start AND closed_at < @end))
 ) d(metric,started_at,ended_at,included) WHERE d.included
), duration_totals AS (
 SELECT names.metric,jsonb_build_object(
   'meanSeconds',avg(extract(epoch FROM d.ended_at-d.started_at)) FILTER
     (WHERE d.started_at IS NOT NULL AND d.ended_at IS NOT NULL AND d.ended_at>=d.started_at),
   'sampleCount',count(d.metric) FILTER
     (WHERE d.started_at IS NOT NULL AND d.ended_at IS NOT NULL AND d.ended_at>=d.started_at),
   'excludedCount',count(d.metric) FILTER
     (WHERE d.started_at IS NULL OR d.ended_at IS NULL OR d.ended_at<d.started_at)) AS value
 FROM (VALUES ('waitSeconds'),('holdToSeatSeconds'),('diningSeconds'),('cleaningSeconds'),('turnoverSeconds')) names(metric)
 LEFT JOIN durations d ON d.metric=names.metric GROUP BY names.metric
), inventory AS (
 -- Only the latest complete snapshot at/before the start plus subsequent edits.
 SELECT id,effective_at,tables FROM floor_configuration_snapshots
 WHERE restaurant_id = @restaurant AND effective_at <= @end
 AND (effective_at > @start OR id=(SELECT id FROM floor_configuration_snapshots
   WHERE restaurant_id = @restaurant AND effective_at <= @start ORDER BY effective_at DESC,id DESC LIMIT 1))
), inventory_spans AS (
 SELECT effective_at,tables,lead(effective_at,1, @end) OVER (ORDER BY effective_at,id) AS until_at FROM inventory
), configuration AS (
 SELECT EXISTS(SELECT 1 FROM inventory WHERE effective_at <= @start) AS complete,
   COALESCE(sum(GREATEST(0,extract(epoch FROM LEAST(until_at, @end)-GREATEST(effective_at, @start))) *
     (SELECT count(*) FROM jsonb_array_elements(tables) item
       WHERE (item->>'inService')::boolean AND (@zone = '' OR item->>'zoneId' = @zone))),0) AS denominator
 FROM inventory_spans
), coverage AS (
 SELECT c.*,(SELECT count(*) FROM service_queues WHERE restaurant_id = @restaurant) AS queues,
   CASE WHEN NOT complete THEN 'HISTORICAL_CONFIGURATION_UNAVAILABLE'
     WHEN (SELECT count(*) FROM service_queues WHERE restaurant_id = @restaurant)>1 THEN 'SHARED_FLOOR_DENOMINATOR_UNDEFINED'
     WHEN denominator<=0 THEN 'NO_IN_SERVICE_TIME' ELSE NULL END AS reason
 FROM configuration c
)
SELECT jsonb_build_object(
 'counts',jsonb_build_object('completed',t.completed,'cancelled',t.cancelled,'noShow',t.no_show,
   'seatedGroups',g.seated,'closedGroups',g.closed,
   'waitingCount',(SELECT count(*) FROM queue_entries e WHERE e.queue_id = @queue AND e.status='WAITING'
     AND (@zone = '' OR EXISTS(SELECT 1 FROM seating_assignments a WHERE a.entry_id=e.id
       AND a.queue_id=e.queue_id AND a.zone_id=CAST(NULLIF(@zone, '') AS uuid))))),
 'metrics',(SELECT jsonb_object_agg(metric,value) FROM duration_totals) || jsonb_build_object(
   'noShowRate',jsonb_build_object('numerator',t.numerator,'denominator',t.denominator,
     'value',t.numerator::numeric/NULLIF(t.denominator,0)),
   'occupiedTableSeconds',g.occupied,
   'utilization',CASE WHEN c.reason IS NULL THEN g.occupied/NULLIF(c.denominator,0) ELSE NULL END),
 'coverage',jsonb_build_object('complete',c.complete,'reason',c.reason,
   'inServiceTableSeconds',CASE WHEN c.complete AND c.queues<=1 THEN c.denominator ELSE NULL END,
   'excludedUnassignedTickets',CASE WHEN @zone = '' THEN 0 ELSE
     (SELECT count(*) FROM queue_entries e WHERE e.queue_id = @queue
       AND e.service_date BETWEEN CAST(@from AS date) AND CAST(@to AS date)
       AND NOT EXISTS(SELECT 1 FROM seating_assignments a WHERE a.entry_id=e.id AND a.queue_id=e.queue_id)) END)
)::text AS result FROM ticket_totals t CROSS JOIN group_totals g CROSS JOIN coverage c
