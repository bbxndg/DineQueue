'use client';

import { useRef, useState } from 'react';
import type { HostEntry } from '@/lib/ticket-types';

export type CancelOutcome = { ok: boolean; error?: string; uncertain?: boolean };

export function HostCancelAction({ entry, busy, cancel }: {
  entry: HostEntry; busy: boolean; cancel: (id: string, reasonCode: string) => Promise<CancelOutcome>;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [reason, setReason] = useState('');
  const [failure, setFailure] = useState<CancelOutcome | null>(null);
  function close() { dialog.current?.close(); setReason(''); setFailure(null); }
  return <>
    <button type="button" disabled={busy} className="action-button-secondary whitespace-nowrap" aria-label={`Cancel ticket ${entry.ticketCode}`}
      onClick={() => { setReason(''); setFailure(null); dialog.current?.showModal(); }}>Cancel ticket</button>
    <dialog ref={dialog} aria-labelledby={`cancel-title-${entry.id}`} className="m-auto w-[calc(100%-2rem)] max-w-lg rounded-2xl border border-wine/30 bg-paper p-6 text-ink shadow-xl backdrop:bg-black/40"
      onCancel={event => { if (busy) event.preventDefault(); else setReason(''); }}>
      <h2 id={`cancel-title-${entry.id}`} className="text-2xl font-semibold">Cancel ticket {entry.ticketCode}?</h2>
      <p className="mt-3 text-sm">Party of {entry.partySize}. Joined {entry.serviceDate}. Only cancel after confirming the customer is no longer waiting. Their ticket history will be kept.</p>
      <label className="mt-5 grid gap-2 font-semibold">Cancellation reason
        <select value={reason} disabled={busy} onChange={e => setReason(e.target.value)} className="min-h-11 w-full rounded-lg border border-wine/30 bg-white px-3">
          <option value="">Choose a reason</option>
          <option value="CUSTOMER_LEFT">Customer left the restaurant</option>
          <option value="CUSTOMER_REQUEST">Customer asked to cancel</option>
          <option value="QUEUE_CLEANUP">Abandoned or old queue entry</option>
        </select>
      </label>
      {failure?.error && <p role="alert" className="mt-4 text-wine">{failure.error}</p>}
      <div className="mt-6 flex flex-wrap gap-3">
        <button type="button" disabled={busy || !reason || !!failure?.uncertain} className="action-button" onClick={async () => { setFailure(null); const result = await cancel(entry.id, reason); if (result.ok) close(); else setFailure(result); }}>{busy ? 'Cancelling…' : 'Confirm cancellation'}</button>
        <button type="button" disabled={busy} className="action-button-secondary" onClick={close}>{failure?.uncertain ? 'Close and review queue' : 'Keep ticket'}</button>
      </div>
    </dialog>
  </>;
}
