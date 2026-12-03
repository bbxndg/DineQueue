'use client';

import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useRouter } from 'next/navigation';
import { appendOperationHistory, countNames, durationNames, readOperations, type OperationFilters, type OperationHistoryPage, type OperationsReport } from '@/lib/operations';

type Snapshot = { filters: OperationFilters; data: OperationHistoryPage | OperationsReport };
const counts = { completed: 'Completed waitlist tickets', cancelled: 'Cancelled tickets', noShow: 'No-show tickets', seatedGroups: 'Seated groups', closedGroups: 'Checked-out groups', waitingCount: 'Waiting now' };
const durations = { waitSeconds: 'Wait until call', holdToSeatSeconds: 'Hold to seat', diningSeconds: 'Dining', cleaningSeconds: 'Cleaning', turnoverSeconds: 'Checkout to clean' };
const number = (value: number) => new Intl.NumberFormat('en-GB', { maximumFractionDigits: 2 }).format(value);
const seconds = (value: number | null) => value === null ? 'Unavailable' : `${number(value)} s`;
const percentage = (value: number | null) => value === null ? 'Unavailable' : `${number(value * 100)}%`;

function HistoryResults({ page }: { page: OperationHistoryPage }) {
  return <>
    <p className="mt-4 text-sm">History uses recorded event times. Legacy ticket rows show their original join time.</p>
    {page.excludesUnassigned && <p className="mt-2 text-sm">This zone filter excludes legacy and unassigned records.</p>}
    {page.items.length === 0 ? <p role="status" className="mt-6">No history records for this period.</p> : <ol className="mt-6 grid gap-4">
      {page.items.map(row => <li key={row.eventKey} className="rounded-xl border border-wine/25 bg-white p-5">
        <h2 className="font-semibold">{row.ticketCode} · {row.action.replaceAll('_', ' ')}</h2>
        {row.reasonCode && <p className="mt-1 text-sm">Reason: {{ CUSTOMER_LEFT: 'Customer left the restaurant', CUSTOMER_REQUEST: 'Customer asked to cancel', QUEUE_CLEANUP: 'Abandoned or old queue entry' }[row.reasonCode] ?? row.reasonCode}</p>}
        <p className="mt-2">{row.partySize} people{row.tableCodes.length > 0 && ` · Tables ${row.tableCodes.join(' + ')}`}</p>
        <p className="mt-2 text-sm">{new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'medium', timeZone: page.timezone }).format(new Date(row.occurredAt))} ({page.timezone})</p>
        {row.origin === 'LEGACY_TICKET' && <p className="mt-2 text-sm">Legacy ticket. Time shown is when it joined.</p>}
      </li>)}
    </ol>}
  </>;
}

function ReportResults({ report }: { report: OperationsReport }) {
  const { metrics, coverage } = report;
  const reasons: Record<string, string> = {
    HISTORICAL_CONFIGURATION_UNAVAILABLE: 'Configuration history does not cover this whole interval.',
    SHARED_FLOOR_DENOMINATOR_UNDEFINED: 'The floor is shared by multiple queues, so a queue-specific utilization denominator is unavailable.',
    NO_IN_SERVICE_TIME: 'No elapsed in-service table time is available for this interval.',
  };
  return <>
    <p className="mt-4 text-sm">Ticket outcomes use service dates. Dining milestones use local event dates. Waiting now is the current queue count.</p>
    <p className="mt-2 text-sm">Completed means the waitlist interaction finished. Dining checkout is counted separately.</p>
    <dl className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">{countNames.map(name => <div key={name} className="rounded-xl border border-wine/25 bg-white p-4"><dt>{counts[name]}</dt><dd className="mt-2 text-2xl font-semibold">{report.counts[name]}</dd></div>)}</dl>
    {report.counts.completed + report.counts.cancelled + report.counts.noShow + report.counts.seatedGroups + report.counts.closedGroups === 0 && <p role="status" className="mt-5">No completed outcomes or dining milestones for this period.</p>}
    <div className="mt-6 overflow-x-auto"><table className="w-full border-collapse text-left text-sm">
      <caption className="pb-3 text-left font-semibold">Durations in seconds. Invalid and incomplete pairs are excluded.</caption>
      <thead><tr>{['Metric', 'Mean', 'Samples', 'Excluded'].map(label => <th key={label} scope="col" className="border-b border-wine/25 p-3">{label}</th>)}</tr></thead>
      <tbody>{durationNames.map(name => <tr key={name}><th scope="row" className="border-b border-wine/15 p-3">{durations[name]}</th><td className="border-b border-wine/15 p-3">{seconds(metrics[name].meanSeconds)}</td><td className="border-b border-wine/15 p-3">{metrics[name].sampleCount}</td><td className="border-b border-wine/15 p-3">{metrics[name].excludedCount}</td></tr>)}</tbody>
    </table></div>
    <dl className="mt-6 grid gap-x-6 gap-y-3 sm:grid-cols-[auto_1fr]">
      <dt>No-show rate</dt><dd>{percentage(metrics.noShowRate.value)} ({metrics.noShowRate.numerator}/{metrics.noShowRate.denominator} called tickets with a terminal outcome)</dd>
      <dt>Occupied table time</dt><dd>{seconds(metrics.occupiedTableSeconds)}</dd>
      <dt>In-service table time</dt><dd>{seconds(coverage.inServiceTableSeconds)}</dd>
      <dt>Table utilization</dt><dd>{percentage(metrics.utilization)}</dd>
    </dl>
    <p className="mt-4 text-sm">{coverage.reason ? reasons[coverage.reason] ?? 'Utilization is unavailable for this interval.' : 'Utilization compares occupied table time with elapsed in-service table time.'}</p>
    {report.zoneId && <p className="mt-2 text-sm">Unassigned tickets excluded by the zone filter: {coverage.excludedUnassignedTickets}.</p>}
    <p className="mt-4 text-sm">Generated {new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'medium', timeZone: report.timezone }).format(new Date(report.generatedAt))} ({report.timezone})</p>
  </>;
}

export function HostOperationsPanel({ view, queueId, queues, zones, today }: {
  view: 'history' | 'analytics'; queueId: string; queues: { id: string; name: string }[]; zones: { id: string; name: string }[]; today: string;
}) {
  const router = useRouter();
  const initial = { from: today, to: today, zoneId: '' };
  const [filters, setFilters] = useState<OperationFilters>(initial);
  const [selectedQueue, setSelectedQueue] = useState(queueId);
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [announcement, setAnnouncement] = useState('');
  const [denied, setDenied] = useState(false);
  const request = useRef<AbortController | null>(null);
  const generation = useRef(0);
  useEffect(() => () => { generation.current++; request.current?.abort(); }, []);

  function clear() {
    generation.current++; request.current?.abort(); setSnapshot(null); setBusy(false); setError(''); setDenied(false); setAnnouncement('');
  }
  function change(next: OperationFilters) { clear(); setFilters(next); }
  async function load(more = false) {
    request.current?.abort();
    const controller = new AbortController(); request.current = controller;
    const current = ++generation.current;
    const cursor = more && snapshot && 'items' in snapshot.data ? snapshot.data.nextCursor : null;
    setBusy(true); setError(''); setAnnouncement(more ? 'Loading additional history records…' : 'Loading operations…');
    try {
      const outcome = await readOperations(view, queueId, filters, cursor, controller.signal);
      if (controller.signal.aborted || current !== generation.current) return;
      if (outcome.kind === 'status') {
        setAnnouncement('');
        if (outcome.status === 401 || outcome.status === 403) {
          setSnapshot(null); setDenied(true); setError('Access to this queue is no longer available.');
          if (outcome.status === 401) { router.replace('/login'); router.refresh(); }
        } else setError(outcome.status === 400 ? 'Choose valid dates spanning at most 31 days and try again.' : 'Unable to load operations. Please try again.');
        return;
      }
      const data = more && snapshot && 'items' in snapshot.data && 'items' in outcome.data
        ? appendOperationHistory(snapshot.data, outcome.data) : outcome.data;
      setSnapshot({ filters: { ...filters }, data }); setDenied(false);
      if ('items' in data) {
        const previous = more && snapshot && 'items' in snapshot.data ? snapshot.data.items.length : 0;
        const summary = more ? `${data.items.length - previous} additional records loaded. ${data.items.length} records total.`
          : `${data.items.length} history records loaded.`;
        setAnnouncement(`${summary}${data.nextCursor === null ? ' End of operations history.' : ''}`);
      } else setAnnouncement('Operations report loaded.');
    } catch {
      if (!controller.signal.aborted && current === generation.current) { setAnnouncement(''); setError('Unable to load operations. Please try again.'); }
    } finally { if (current === generation.current) setBusy(false); }
  }
  function submit(event: FormEvent) { event.preventDefault(); void load(); }
  const currentZone = snapshot ? zones.find(zone => zone.id === snapshot.filters.zoneId)?.name ?? 'All zones' : '';
  return <section className="mt-6">
    <p role="status" aria-live="polite" aria-atomic="true" className="sr-only">{announcement}</p>
    <label className="grid max-w-md gap-2">Queue<select value={selectedQueue} onChange={event => { clear(); setSelectedQueue(event.target.value); router.push(`/host/${view}?queueId=${encodeURIComponent(event.target.value)}`); }} className="min-h-11 rounded-lg border border-wine/30 bg-white px-3">{queues.map(queue => <option key={queue.id} value={queue.id}>{queue.name}</option>)}</select></label>
    <form onSubmit={submit} className="mt-5 flex flex-wrap items-end gap-4">
      <label className="grid gap-2">From<input required type="date" value={filters.from} onChange={event => change({ ...filters, from: event.target.value })} className="min-h-11 rounded-lg border border-wine/30 bg-white px-3" /></label>
      <label className="grid gap-2">To<input required type="date" value={filters.to} onChange={event => change({ ...filters, to: event.target.value })} className="min-h-11 rounded-lg border border-wine/30 bg-white px-3" /></label>
      <label className="grid gap-2">Zone<select value={filters.zoneId} onChange={event => change({ ...filters, zoneId: event.target.value })} className="min-h-11 rounded-lg border border-wine/30 bg-white px-3"><option value="">All zones</option>{zones.map(zone => <option key={zone.id} value={zone.id}>{zone.name}</option>)}</select></label>
      <button disabled={busy || denied || selectedQueue !== queueId} className="min-h-11 rounded-lg bg-wine px-5 font-semibold text-white disabled:opacity-50">{busy ? 'Loading…' : 'Apply filters'}</button>
      <button type="button" onClick={() => change(initial)} className="min-h-11 rounded-lg border border-wine px-4">Reset filters</button>
    </form>
    {error && <p role="alert" className="mt-5 rounded-lg border border-wine/30 p-4">{error}{snapshot && ' Showing the last successful result.'}</p>}
    {!snapshot && !busy && !error && <p className="mt-5">Choose a date range and apply filters.</p>}
    {snapshot && <div aria-label="Operations results" aria-busy={busy} className="mt-8">
      <p className="font-semibold">{snapshot.filters.from} to {snapshot.filters.to} · {currentZone} · {snapshot.data.timezone}{error && ' · Previous result'}</p>
      {'items' in snapshot.data ? <HistoryResults page={snapshot.data} /> : <ReportResults report={snapshot.data} />}
      {'items' in snapshot.data && snapshot.data.items.length > 0 && <button onClick={() => { if (!busy && !denied && snapshot.data && 'items' in snapshot.data && snapshot.data.nextCursor) void load(true); }} aria-disabled={busy || denied || !snapshot.data.nextCursor} className="mt-6 min-h-11 rounded-lg border border-wine px-5 aria-disabled:opacity-50">Load more</button>}
      {'items' in snapshot.data && snapshot.data.items.length > 0 && snapshot.data.nextCursor === null && <p className="mt-5 text-sm">End of operations history.</p>}
    </div>}
  </section>;
}
