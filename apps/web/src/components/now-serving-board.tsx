'use client';

import { useEffect, useState } from 'react';
import { createPoller } from '@/lib/poll-coordinator';
import { readNowServing, type NowServing } from '@/lib/now-serving';

type View = { kind: 'loading' } | { kind: 'serving'; data: NowServing } | { kind: 'missing' } | { kind: 'unavailable' };

/**
 * Public now-serving board. Polls every 5 s only while visible, one read in
 * flight, obsolete reads aborted on hide/unmount, immediate read when visible
 * again (shared Lab 7 coordinator). Any failure clears the current call and
 * shows "unavailable" instead of a possibly stale call.
 */
export function NowServingBoard({ slug }: { slug: string }) {
  const [view, setView] = useState<View>({ kind: 'loading' });
  const [announcement, setAnnouncement] = useState('');

  useEffect(() => {
    let previous = '';
    const show = (next: View) => {
      setView(next);
      const key = next.kind === 'serving' ? JSON.stringify(next.data.tickets.map(t => [t.serviceDate, t.ticketCode])) : next.kind;
      if (key === previous) return;
      previous = key;
      setAnnouncement(next.kind === 'serving' ? (next.data.tickets.length ? `Now calling ${next.data.tickets.map(t => t.ticketCode).join(', ')}. Please come to the host.` : 'No ticket is being called right now.') : next.kind === 'missing' ? 'This display is not available.' : 'Display unavailable. Trying again shortly.');
    };
    const visible = () => document.visibilityState === 'visible';
    const poller = createPoller<NowServing | null>({
      read: signal => readNowServing(slug, signal),
      onData: data => show(data === null ? { kind: 'missing' } : { kind: 'serving', data }),
      onFailure: () => show({ kind: 'unavailable' }),
      // Not expected (404 is mapped to data); still never keep an old call on screen.
      onAccessLost: () => show({ kind: 'missing' }),
      isVisible: visible,
    });
    const onVisibility = () => poller.visibilityChanged();
    poller.start();
    void poller.refresh();
    document.addEventListener('visibilitychange', onVisibility);
    return () => { document.removeEventListener('visibilitychange', onVisibility); poller.stop(); };
  }, [slug]);

  return <section aria-labelledby="now-serving-heading" className="mt-10">
    <h1 id="now-serving-heading" className="text-3xl font-semibold sm:text-5xl">Now serving</h1>
    <p role="status" aria-live="polite" aria-atomic="true" className="sr-only" data-testid="call-announcement">{announcement}</p>
    <div className="mt-8" data-testid="now-serving">
      {view.kind === 'loading' && <p className="text-xl">Loading…</p>}
      {view.kind === 'missing' && <p className="text-xl">This display is not available.</p>}
      {view.kind === 'unavailable' && <p className="text-xl">Display unavailable. Trying again shortly.</p>}
      {view.kind === 'serving' && <div className="grid gap-8">
        <div className="rounded-3xl bg-wine p-6 text-white sm:p-10">
          {view.data.tickets.length === 0
            ? <p className="text-xl">No ticket is being called right now.</p>
            : <>
              <p className="text-sm font-semibold uppercase tracking-widest">Latest call · Please come to the host</p>
              <p className="mt-4 break-words text-6xl font-bold tracking-tight sm:text-8xl" data-testid="called-code">{view.data.tickets[0].ticketCode}</p>
              {view.data.tickets.length > 1 && <div className="mt-8 border-t border-white/30 pt-5">
                <h2 className="text-lg font-semibold">Also being called</h2>
                <ul aria-label="Other called tickets" className="mt-3 flex flex-wrap gap-4">
                  {view.data.tickets.slice(1).map(t => <li key={`${t.serviceDate}:${t.ticketCode}`} className="rounded-xl border border-white/40 px-4 py-2 text-3xl font-semibold" ><span data-testid="called-code">{t.ticketCode}</span></li>)}
                </ul>
              </div>}
            </>}
        </div>
        <section aria-labelledby="waiting-heading" className="rounded-3xl border border-wine/20 bg-white p-6 sm:p-8">
          <h2 id="waiting-heading" className="text-2xl font-semibold">Waiting ({view.data.waiting.length})</h2>
          <p className="mt-2 text-sm">Listed in join order. Calls depend on party readiness and available tables; this is not a guaranteed calling order.</p>
          {view.data.waiting.length === 0 ? <p className="mt-6">No parties are waiting.</p> : <ol aria-label="Waiting tickets" className="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
            {view.data.waiting.map(t => <li key={`${t.serviceDate}:${t.ticketCode}`} className="rounded-xl border border-wine/20 bg-wine/5 px-4 py-4 text-center text-2xl font-semibold" ><span data-testid="waiting-code">{t.ticketCode}</span></li>)}
          </ol>}
        </section>
      </div>}

    </div>
    <p className="mt-10 text-sm">Please wait for your ticket number to appear.</p>
  </section>;
}
