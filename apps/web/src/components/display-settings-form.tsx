'use client';

import Link from 'next/link';
import { useState, type FormEvent } from 'react';
import { useRouter } from 'next/navigation';
import { parseDisplaySettings, type DisplaySettings } from '@/lib/display-settings';
import { displaySlugPattern } from '@/lib/now-serving';

const messages: Record<string, string> = {
  STALE_SETTINGS: 'These settings were changed elsewhere. Reload to see the latest version before saving.',
  DISPLAY_SLUG_TAKEN: 'That display address is already used by another queue. Choose a different one.',
  VALIDATION_ERROR: 'Use 3–64 lowercase letters, numbers or hyphens, starting with a letter or number.',
  CSRF_REJECTED: 'This change could not be verified. Reload the page and try again.',
};

export function DisplaySettingsForm({ queueId, initial, csrfToken }: { queueId: string; initial: DisplaySettings; csrfToken: string }) {
  const router = useRouter();
  const [saved, setSaved] = useState(initial);
  const [slug, setSlug] = useState(initial.slug ?? '');
  const [enabled, setEnabled] = useState(initial.enabled);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const validSlug = displaySlugPattern.test(slug);

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    if (!validSlug) { setError(messages.VALIDATION_ERROR); return; }
    setBusy(true); setError(''); setNotice('');
    try {
      const response = await fetch(`/api/v1/host/queues/${encodeURIComponent(queueId)}/display-settings`, {
        method: 'PUT', credentials: 'same-origin', cache: 'no-store',
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
        body: JSON.stringify({ expectedVersion: saved.version, enabled, slug }),
      });
      if (response.status === 401) { router.replace('/login'); return; }
      if (!response.ok) {
        let code = '';
        try { code = (await response.json()).error?.code ?? ''; } catch { /* generic message */ }
        setError(messages[code] ?? (response.status === 403 ? 'You no longer have permission to change this display.' : 'The settings could not be saved. Please try again.'));
        return;
      }
      const next = parseDisplaySettings(await response.json());
      setSaved(next); setSlug(next.slug ?? ''); setEnabled(next.enabled);
      setNotice(next.enabled ? 'Saved. The public display is on.' : 'Saved. The public display is off.');
    } catch {
      setError('Unable to connect. Your settings may not have been saved; reload before trying again.');
    } finally { setBusy(false); }
  }

  return <form onSubmit={save} className="mt-6 grid w-full min-w-0 max-w-xl grid-cols-1 gap-5 [overflow-wrap:anywhere]" aria-busy={busy}>
    <label className="grid min-w-0 gap-2 font-semibold">Display address
      <span className="text-sm font-normal">Used in the public link. 3–64 lowercase letters, numbers and hyphens.</span>
      <input value={slug} onChange={e => setSlug(e.target.value)} aria-invalid={slug !== '' && !validSlug} autoComplete="off" spellCheck={false}
        className="min-h-11 w-full min-w-0 max-w-full rounded-lg border border-wine/30 bg-white px-3 font-normal" />
    </label>
    <label className="flex items-center gap-3 font-semibold">
      <input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} className="h-5 w-5" />
      Show the public now-serving display
    </label>
    <p className="text-sm">The public display shows only the ticket codes currently being called. No names or other details are shown.</p>
    <div className="flex flex-wrap items-center gap-4">
      <button disabled={busy} className="min-h-11 rounded-lg bg-wine px-5 font-semibold text-white disabled:opacity-60">{busy ? 'Saving…' : 'Save display settings'}</button>
      <button type="button" disabled={busy} onClick={() => router.refresh()} className="min-h-11 font-semibold text-wine underline disabled:opacity-60">Reload</button>
    </div>
    {error && <p role="alert" className="text-wine">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    <p className="text-sm" data-testid="display-status">Current: {saved.enabled ? 'On' : 'Off'}{saved.slug ? ` · /public/now-serving/${saved.slug}` : ''} · version {saved.version}</p>
    {saved.enabled && saved.slug && <Link href={`/public/now-serving/${saved.slug}`} prefetch={false} target="_blank" className="font-semibold text-wine underline">Open public display</Link>}
  </form>;
}
