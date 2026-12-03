import { HostNavigationLink as Link } from '@/components/host-navigation-link';
import { redirect } from 'next/navigation';
import { requireSession, backendGet } from '@/lib/auth';
import { assignedQueues } from '@/lib/host';
import { parseDisplaySettings, type DisplaySettings } from '@/lib/display-settings';
import { DisplaySettingsForm } from '@/components/display-settings-form';
import { SignOut } from '@/components/sign-out';

// S3 Feat 6: public display settings need the queue grant and the restaurant
// configuration grant (Feat 5). The queue comes only from the assigned list.
export default async function DisplaySettingsPage({ searchParams }: { searchParams: Promise<{ queueId?: string | string[] }> }) {
  const session = await requireSession();
  if (session.user.role !== 'HOST') redirect('/');
  const queues = await assignedQueues();
  const requested = (await searchParams).queueId;
  const queue = requested === undefined ? queues[0] : queues.find(q => q.id === requested);
  let settings: DisplaySettings | null = null;
  let message = '';
  if (!queue) message = requested ? 'This queue is not available to your account.' : 'No queue is assigned to your account.';
  else {
    let response: Response | null | undefined;
    try { response = await backendGet(`/api/v1/host/queues/${encodeURIComponent(queue.id)}/display-settings`); } catch { /* shown below */ }
    if (response === null || response?.status === 401) redirect('/login');
    if (response?.status === 403) message = 'Your account has no floor configuration permission for this restaurant, so it cannot change the public display.';
    else if (response?.ok) {
      try { settings = parseDisplaySettings(await response.json()); } catch { message = 'Display settings could not be loaded. Reload to try again.'; }
    } else message = 'Display settings could not be loaded. Reload to try again.';
  }
  return <main className="mx-auto min-h-screen max-w-5xl px-4 py-8 sm:px-6">
    <header className="flex items-center justify-between gap-4 border-b border-wine/20 pb-6"><p className="text-xl font-semibold text-wine">DineQueue · Host</p><SignOut csrfToken={session.csrfToken} /></header>
    <h1 className="mt-8 text-3xl font-semibold">Public display</h1>
    <nav aria-label="Host navigation" className="host-nav-group mt-4 flex flex-wrap gap-4">
      <Link href={queue ? `/host/queue?queue=${encodeURIComponent(queue.id)}` : '/host/queue'} prefetch={false} className="action-button">Queue board</Link>
      <Link href={queue ? `/host/floor?queueId=${encodeURIComponent(queue.id)}` : '/host/floor'} prefetch={false} className="action-button">Restaurant floor</Link>
      {queues.length > 1 && queues.map(q => <Link key={q.id} href={`/host/display?queueId=${encodeURIComponent(q.id)}`} prefetch={false}
        aria-current={q.id === queue?.id ? 'page' : undefined} className="action-button">{q.name}</Link>)}
    </nav>
    {queue && <p className="mt-4 text-lg">{queue.restaurantName} · {queue.name}</p>}
    {message ? <p role="alert" className="mt-6">{message}</p>
      : settings && queue && <DisplaySettingsForm key={`${queue.id}:${settings.version}`} queueId={queue.id} initial={settings} csrfToken={session.csrfToken} />}
  </main>;
}
