import Link from 'next/link';
import { redirect } from 'next/navigation';
import { requireSession, backendGet } from '@/lib/auth';
import { assignedQueues } from '@/lib/host';
import { parseFloor } from '@/lib/floor';
import { localOperationDate } from '@/lib/operations';
import { HostOperationsPanel } from '@/components/host-operations-panel';
import { SignOut } from '@/components/sign-out';

export async function HostOperationsPage({ view, searchParams }: {
  view: 'history' | 'analytics'; searchParams: Promise<{ queueId?: string | string[] }>;
}) {
  const session = await requireSession();
  if (session.user.role !== 'HOST') redirect('/');
  const queues = await assignedQueues();
  const requested = (await searchParams).queueId;
  const queue = requested === undefined ? queues[0] : queues.find(q => q.id === requested);
  let zones: { id: string; name: string }[] = [];
  let denied = false;
  let zonesUnavailable = false;
  if (queue) {
    let response: Response | null = null;
    try { response = await backendGet(`/api/v1/host/queues/${encodeURIComponent(queue.id)}/floor`); }
    catch { zonesUnavailable = true; }
    if (response?.status === 401) redirect('/login');
    if (response?.status === 403) denied = true;
    else if (response?.ok) {
      try { zones = parseFloor(await response.json(), queue.id).zones; }
      catch { zonesUnavailable = true; }
    } else zonesUnavailable = true;
  }
  const id = queue ? encodeURIComponent(queue.id) : '';
  return <main className="mx-auto min-h-screen max-w-5xl px-4 py-8 sm:px-6">
    <header className="flex items-center justify-between gap-4 border-b border-wine/20 pb-6"><p className="text-xl font-semibold text-wine">DineQueue · Host</p><SignOut csrfToken={session.csrfToken} /></header>
    <h1 className="mt-8 text-3xl font-semibold">{view === 'history' ? 'Operations history' : 'Operations analytics'}</h1>
    <nav aria-label="Host navigation" className="mt-4 flex flex-wrap gap-4">
      <Link href={`/host/queue?queue=${id}`} className="min-h-11 py-2 text-wine underline">Queue board</Link>
      <Link href={`/host/floor?queueId=${id}`} className="min-h-11 py-2 text-wine underline">Restaurant floor</Link>
      <Link href={`/host/history?queueId=${id}`} aria-current={view === 'history' ? 'page' : undefined} className="min-h-11 py-2 text-wine underline">History</Link>
      <Link href={`/host/analytics?queueId=${id}`} aria-current={view === 'analytics' ? 'page' : undefined} className="min-h-11 py-2 text-wine underline">Analytics</Link>
    </nav>
    {!queue || denied ? <p role="alert" className="mt-6">{requested ? 'This queue is not available to your account.' : 'No queue is assigned to your account.'}</p> : <>
      <p className="mt-4 text-lg">{queue.restaurantName} · {queue.name}</p>
      {zonesUnavailable && <p className="mt-3 text-sm">Zone choices are temporarily unavailable. You can still query all zones.</p>}
      <HostOperationsPanel key={`${view}:${queue.id}`} view={view} queueId={queue.id} queues={queues} zones={zones} today={localOperationDate(queue.timezone)} />
    </>}
  </main>;
}
