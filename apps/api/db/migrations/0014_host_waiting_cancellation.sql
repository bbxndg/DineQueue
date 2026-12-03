-- Retain customer cancellation history; add audited Host cancellation of WAITING.
ALTER TABLE queue_entries
 ADD COLUMN cancel_reason text CHECK (cancel_reason IN ('CUSTOMER_LEFT','CUSTOMER_REQUEST','QUEUE_CLEANUP')),
 DROP CONSTRAINT chk_queue_entry_lifecycle,
ADD CONSTRAINT chk_queue_entry_lifecycle CHECK (
 (status='WAITING' AND called_at IS NULL AND called_by IS NULL AND completed_at IS NULL AND completed_by IS NULL AND cancelled_at IS NULL AND cancelled_by IS NULL AND no_show_at IS NULL AND no_show_by IS NULL AND no_show_reason IS NULL)
 OR (status='CALLED' AND called_at IS NOT NULL AND called_by IS NOT NULL AND completed_at IS NULL AND completed_by IS NULL AND cancelled_at IS NULL AND cancelled_by IS NULL AND no_show_at IS NULL AND no_show_by IS NULL AND no_show_reason IS NULL)
 OR (status='COMPLETED' AND called_at IS NOT NULL AND called_by IS NOT NULL AND completed_at IS NOT NULL AND completed_by IS NOT NULL AND cancelled_at IS NULL AND cancelled_by IS NULL AND no_show_at IS NULL AND no_show_by IS NULL AND no_show_reason IS NULL)
 OR (status='CANCELLED' AND called_at IS NULL AND called_by IS NULL AND completed_at IS NULL AND completed_by IS NULL AND cancelled_at IS NOT NULL AND ((cancel_reason IS NULL AND cancelled_by=customer_id) OR (cancel_reason IS NOT NULL AND cancel_reason IN ('CUSTOMER_LEFT','CUSTOMER_REQUEST','QUEUE_CLEANUP') AND cancelled_by<>customer_id)) AND cancelled_by IS NOT NULL AND no_show_at IS NULL AND no_show_by IS NULL AND no_show_reason IS NULL)
 OR (status='NO_SHOW' AND called_at IS NOT NULL AND called_by IS NOT NULL AND completed_at IS NULL AND completed_by IS NULL AND cancelled_at IS NULL AND cancelled_by IS NULL AND no_show_at IS NOT NULL AND no_show_reason IS NOT NULL AND ((no_show_reason='HOLD_EXPIRED' AND no_show_by IS NULL) OR (no_show_reason='CUSTOMER_ABSENT' AND no_show_by IS NOT NULL))));
ALTER TABLE queue_entries ADD CONSTRAINT chk_cancel_reason_terminal CHECK (status='CANCELLED' OR cancel_reason IS NULL);
ALTER TABLE operation_events DROP CONSTRAINT chk_operation_event_assignment,
 ADD CONSTRAINT chk_operation_event_assignment CHECK (
 (action='HOST_CANCEL' AND assignment_id IS NULL AND actor_id IS NOT NULL
  AND from_state='WAITING' AND to_state='CANCELLED'
  AND metadata->>'reasonCode' IS NOT NULL
  AND metadata->>'reasonCode' IN ('CUSTOMER_LEFT','CUSTOMER_REQUEST','QUEUE_CLEANUP'))
 OR (action<>'HOST_CANCEL' AND (assignment_id IS NOT NULL
  OR (action='CUSTOMER_CANCEL' AND from_state='WAITING' AND to_state='CANCELLED' AND actor_id IS NOT NULL))));
