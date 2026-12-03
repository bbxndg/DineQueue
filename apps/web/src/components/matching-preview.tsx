'use client';
import { useEffect, useState } from 'react';
import { CallHoldControl, type CallPreview, type SeatingMutation } from '@/components/seating-controls';
import { useRouter } from 'next/navigation';
import type { FloorSnapshot, FloorTable } from '@/lib/floor';

type Preview = CallPreview & { skipped: { ticketCode: string; reasonCode: string }[] };
export function MatchingPreview({ blockedReason, queueId, floor, tables, stale, disabled, mutate }: { blockedReason?: string | null; queueId: string; floor: FloorSnapshot; tables: FloorTable[]; stale: boolean; disabled: boolean; mutate: SeatingMutation }) {
  const router = useRouter();
  const [outcome, setOutcome] = useState<{ key: string; data?: Preview; error?: string } | null>(null);
  const selection = tables.map(t => `${t.id}:${t.version}`).join(',');
  const requestKey = `${queueId}:${floor.serverNow}:${floor.layoutVersion}:${selection}`;
  const result = outcome?.key === requestKey ? outcome.data : null;
  const failure = outcome?.key === requestKey ? outcome.error : '';
  const pending = tables.length > 0 && !stale && !blockedReason && outcome?.key !== requestKey;
  // Each authoritative floor refresh invalidates the advisory snapshot as parties
  // may have changed even when table versions are identical.
  useEffect(() => {
    if (!selection || stale || blockedReason) return;
    const abort = new AbortController();
    const query = new URLSearchParams(); selection.split(',').forEach(t => query.append('tableId', t.split(':')[0]));
    void fetch(`/api/v1/host/queues/${encodeURIComponent(queueId)}/matching?${query}`, { cache: 'no-store', credentials: 'same-origin', signal: abort.signal })
      .then(async response => {
        if (response.status === 401) { router.replace('/login'); throw new Error('Your session has ended.'); }
        if (!response.ok) {
          let code = ''; try { code = (await response.json()).error?.code ?? ''; } catch { /* generic response */ }
          throw new Error(code === 'STRAIGHT_TABLE_TRIPLE' ? 'Three tables in a straight line cannot be combined. Choose a connected pair or an L-shaped group.' : response.status === 403 ? 'Access to matching was denied.' : 'The selected tables cannot be matched. Check availability and approved connections.');
        }
        const value: Preview = await response.json();
        if (!Array.isArray(value.candidates) || !Array.isArray(value.skipped) || value.layoutVersion !== floor.layoutVersion) throw new Error('Floor changed. Refresh the selection.');
        if (!abort.signal.aborted) setOutcome({ key: requestKey, data: value });
      }).catch(error => { if (!abort.signal.aborted) setOutcome({ key: requestKey, error: error instanceof Error ? error.message : 'Preview could not be loaded.' }); });
    return () => abort.abort();
  // table key is stable across renders, while floor changes after settled polling.
  }, [blockedReason, queueId, floor.layoutVersion, requestKey, selection, stale, router]);
  return <aside aria-label="Matching preview" className="mt-4 grid gap-2" aria-live="polite">
    <h3 className="font-semibold">Matching preview</h3>
    {stale ? <p>Refresh the floor before requesting a match.</p> : blockedReason ? <p>Choose another combination to continue. No tables have been held.</p> : pending ? <p>Finding the oldest fitting ready party…</p> : failure ? <p role="alert">{failure}</p> : result ? <>
      {result.availabilityReason ? <p>{result.availabilityReason.toLowerCase().replaceAll('_', ' ')}.</p> : result.entry && <p><strong>{result.entry.ticketCode}</strong> · {result.entry.partySize} people · Ready</p>}
      {result.candidates.map(c => <p key={c.tableIds.join(':')}>{c.totalSeats} seats · {c.selectionReason === 'RECOMMENDED' ? 'Recommended set' : 'Alternative valid set'}</p>)}
      {result.skipped.map(s => <p key={s.ticketCode}>{s.ticketCode}: {s.reasonCode.toLowerCase().replaceAll('_', ' ')}</p>)}
      <p className="text-sm">Preview does not hold tables until you confirm.</p>
      <CallHoldControl key={JSON.stringify([result.entry?.id, result.entryVersion, result.layoutVersion, result.candidates])} preview={result} floor={floor} disabled={disabled || stale} mutate={mutate} />
    </> : <p>Select available tables to preview a match.</p>}
  </aside>;
}
