'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { FloorLayoutEditor } from '@/components/floor-layout-editor';
import { useRouter } from 'next/navigation';
import {
  describeChanges, draftFrom, draftProblems, isDirty, isNew, nextKey, nextTablePosition, pairPreview, parseConfiguration, rebaseDraft, toRequest,
  type Draft, type DraftConnection, type DraftTable, type FloorConfiguration, type SetupQueue,
} from '@/lib/floor-setup';

type Stale = { latest: FloorConfiguration; changes: string[] };
type ApiError = { code: string; message: string };

// Stable, human order for pair labels (T4 + T5), independent of UUID order.
const byCode = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true });
// Native maxLength counts UTF-16 units; draftProblems applies the API's Unicode code-point limits.
const field = 'mt-1 block min-h-11 w-full rounded border border-ink/40 bg-white px-2';
const button = 'min-h-11 rounded border border-wine px-3 text-wine disabled:cursor-not-allowed disabled:opacity-50';
const primary = 'min-h-11 rounded bg-wine px-4 font-semibold text-white disabled:cursor-not-allowed disabled:opacity-50';

async function errorOf(response: Response): Promise<ApiError> {
  try {
    const body = await response.json();
    if (typeof body?.error?.code === 'string') return { code: body.error.code, message: String(body.error.message ?? '') };
  } catch { /* fall through */ }
  return { code: 'UNAVAILABLE', message: 'The floor service is temporarily unavailable.' };
}

export function FloorSetupEditor({ restaurantId, initial, csrfToken }: { restaurantId: string; initial: FloorConfiguration | null; csrfToken: string }) {
  const router = useRouter();
  const [cfg, setCfg] = useState<FloorConfiguration | null>(initial);
  const [draft, setDraft] = useState<Draft | null>(initial ? draftFrom(initial) : null);
  const [stale, setStale] = useState<Stale | null>(null);
  const [conflicts, setConflicts] = useState<string[]>([]);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState(initial ? '' : 'The floor configuration could not be loaded.');
  const [busy, setBusy] = useState(false);
  const [uncertainSave, setUncertainSave] = useState(false);
  const [denied, setDenied] = useState(false);
  const [picker, setPicker] = useState({ zoneRef: '', aRef: '', bRef: '' });
  const [target, setTarget] = useState<SetupQueue | null>(null);
  const [dialogError, setDialogError] = useState('');
  const dialog = useRef<HTMLDialogElement>(null);
  const [showArchived, setShowArchived] = useState(false);
  const activationKeys = useRef(new Map<string, string>());
  const url = `/api/v1/host/restaurants/${encodeURIComponent(restaurantId)}/floor-configuration`;

  const dirty = !!cfg && !!draft && isDirty(draft, cfg);
  const problems = useMemo(() => (cfg && draft ? draftProblems(draft, cfg) : []), [cfg, draft]);

  // Unsaved changes: warn on reload/close and on in-app link navigation.
  useEffect(() => {
    if (!dirty) return;
    const unload = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
    const click = (event: MouseEvent) => {
      const link = (event.target as Element | null)?.closest?.('a[href]');
      if (link && !link.getAttribute('href')?.startsWith('#') && !window.confirm('Leave floor setup? Your unsaved layout changes will be lost.')) {
        event.preventDefault(); event.stopPropagation();
      }
    };
    window.addEventListener('beforeunload', unload);
    document.addEventListener('click', click, true);
    return () => { window.removeEventListener('beforeunload', unload); document.removeEventListener('click', click, true); };
  }, [dirty]);

  const handleAuth = useCallback((status: number) => {
    if (status === 401) { setCfg(null); setDraft(null); router.replace('/login'); return true; }
    if (status === 403 || status === 404) { setDenied(true); setCfg(null); setDraft(null); setStale(null); return true; }
    return false;
  }, [router]);

  const fetchLatest = useCallback(async (): Promise<FloorConfiguration | null> => {
    const response = await fetch(url, { credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' }, signal: AbortSignal.timeout(10000) });
    if (handleAuth(response.status)) return null;
    if (!response.ok) throw new Error('read failed');
    return parseConfiguration(await response.json(), restaurantId);
  }, [url, restaurantId, handleAuth]);

  const reload = async () => {
    setError(''); setBusy(true);
    try {
      const latest = await fetchLatest();
      if (latest) { setUncertainSave(false); setCfg(latest); setDraft(draftFrom(latest)); setStale(null); setConflicts([]); setNotice(`Loaded layout version ${latest.layoutVersion}.`); }
    } catch { setError('The floor configuration could not be loaded. Try again.'); }
    finally { setBusy(false); }
  };

  const save = async () => {
    if (!cfg || !draft || busy || uncertainSave || stale || problems.length) return;
    setBusy(true); setError(''); setNotice('');
    try {
      const response = await fetch(url, { method: 'PUT', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken }, body: JSON.stringify(toRequest(draft)), signal: AbortSignal.timeout(10000) });
      if (handleAuth(response.status)) return;
      if (response.ok) {
        const saved = parseConfiguration(await response.json(), restaurantId);
        const created = (saved.created?.tables.length ?? 0) + (saved.created?.zones.length ?? 0);
        setCfg(saved); setDraft(draftFrom(saved)); setStale(null); setConflicts([]);
        setNotice(saved.layoutVersion === draft.baseVersion ? 'No changes to save.' : `Layout saved as version ${saved.layoutVersion}${created ? `; ${created} new item${created > 1 ? 's' : ''} created` : ''}. Seating was not changed.`);
        return;
      }
      const failure = await errorOf(response);
      if (failure.code === 'STALE_LAYOUT') {
        const latest = await fetchLatest();
        if (latest) setStale({ latest, changes: describeChanges(cfg, latest) });
        setError('Not saved: the layout changed since you loaded it. Your edits are kept below — review the changes and choose how to continue.');
        return;
      }
      if (failure.code === 'TABLE_BUSY' || failure.code === 'HISTORY_PROTECTED') {
        // Operational state may have changed without a new layout version.
        const latest = await fetchLatest().catch(() => null);
        if (latest && latest.layoutVersion === draft.baseVersion) setCfg(latest);
        else if (latest) setStale({ latest, changes: describeChanges(cfg, latest) });
      }
      setError(`Not saved: ${failure.message || 'the layout could not be saved.'} Your edits are kept.`);
    } catch {
      setUncertainSave(true);
      setError('The save outcome could not be confirmed. Your draft is kept. Check the saved layout before saving again.');
    } finally { setBusy(false); }
  };

  const applyLatest = (keepMine: boolean) => {
    if (!stale || !cfg || !draft) return;
    if (keepMine) {
      const merged = rebaseDraft(draft, cfg, stale.latest);
      setDraft(merged.draft); setConflicts(merged.conflicts);
      setNotice(`Your edits were reapplied to version ${stale.latest.layoutVersion}. Review them, then save again.`);
    } else {
      setDraft(draftFrom(stale.latest)); setConflicts([]);
      setNotice(`Your edits were discarded; showing version ${stale.latest.layoutVersion}.`);
    }
    setUncertainSave(false); setCfg(stale.latest); setStale(null); setError('');
  };

  const checkSavedLayout = async () => {
    if (!cfg || busy) return;
    setBusy(true);
    try {
      const latest = await fetchLatest();
      if (latest) { setStale({ latest, changes: describeChanges(cfg, latest) }); setError('Review the saved layout below. Your draft is kept until you choose to load the saved version.'); }
    } catch { setError('The saved layout could not be checked. Your draft is kept; try checking again.'); }
    finally { setBusy(false); }
  };

  // Draft editing helpers.
  const zoneName = (ref: string) => draft?.zones.find(z => z.ref === ref)?.name.trim() || 'Unnamed zone';
  const tableCode = (ref: string) => draft?.tables.find(t => t.ref === ref)?.code.trim() || '?';
  const update = (change: (d: Draft) => Draft) => setDraft(d => (d ? change(d) : d));
  const setTable = (ref: string, patch: Partial<DraftTable>) => update(d => ({ ...d, tables: d.tables.map(t => (t.ref === ref ? { ...t, ...patch } : t)) }));
  // Retiring keeps saved connections (inactive) and drops unsaved ones.
  const saved = (c: DraftConnection) => !!cfg?.connections.some(v => (v.tableLowId === c.aRef && v.tableHighId === c.bRef) || (v.tableLowId === c.bRef && v.tableHighId === c.aRef));
  const retireEdges = (d: Draft, touches: (c: DraftConnection) => boolean): Draft => ({
    ...d, connections: d.connections.filter(c => saved(c) || !touches(c)).map(c => (touches(c) ? { ...c, isActive: false } : c)),
  });
  const setService = (ref: string, inService: boolean) => setTable(ref, { inService });
  const setZoneActive = (ref: string, isActive: boolean) => update(d => ({ ...d, zones: d.zones.map(z => z.ref === ref ? { ...z, isActive } : z) }));
  const archiveTable = (ref: string, archived: boolean) => {
    if (busy || stale || cfg?.tables.find(t => t.id === ref)?.busy) return;
    if (archived && !window.confirm('Archive this table? It will leave the working floor after Save changes. Its history and settings are kept.')) return;
    setTable(ref, { archived });
  };
  const archiveZone = (ref: string, archived: boolean) => {
    if (busy || stale || cfg?.tables.some(t => t.zoneId === ref && t.busy)) return;
    if (archived && !window.confirm('Archive this zone and hide its tables from the working floor after Save changes? History and settings are kept.')) return;
    update(d => ({ ...d, zones: d.zones.map(z => z.ref === ref ? { ...z, archived } : z) }));
  };
  const addZone = () => update(d => ({ ...d, zones: [...d.zones, { ref: nextKey('zone', d), name: '', isActive: true }] }));
  const addTable = (zoneRef?: string) => {
    if (!draft) return undefined;
    const ref = nextKey('table', draft);
    update(d => {
      const zone = d.zones.find(z => z.ref === zoneRef && !z.archived) ?? d.zones.find(z => z.isActive && !z.archived) ?? d.zones.find(z => !z.archived);
      if (!zone) return d;
    let n = d.tables.length + 1;
      while (d.tables.some(t => t.code.trim().toLowerCase() === `t${n}`)) n++;
      const targetZone = zone?.ref ?? '';
      return { ...d, tables: [...d.tables, { ref, zoneRef: targetZone, code: `T${n}`, capacity: 2, inService: !!zone?.isActive, ...nextTablePosition(d, targetZone) }] };
    });
    return ref;
  };
  const removeNew = (ref: string) => update(d => ({
    ...d, zones: d.zones.filter(z => z.ref !== ref), tables: d.tables.filter(t => t.ref !== ref),
    connections: d.connections.filter(c => c.aRef !== ref && c.bRef !== ref && c.zoneRef !== ref),
  }));
  const approvePair = () => {
    if (!draft || !picker.aRef || !picker.bRef || picker.aRef === picker.bRef) return;
    const [a, b] = picker.aRef < picker.bRef ? [picker.aRef, picker.bRef] : [picker.bRef, picker.aRef];
    const existing = draft.connections.find(c => (c.aRef === a && c.bRef === b) || (c.aRef === b && c.bRef === a));
    const label = [tableCode(a), tableCode(b)].sort(byCode).join(' + ');
    setDraft(existing ? { ...draft, connections: draft.connections.map(c => (c === existing ? { ...c, isActive: true } : c)) }
      : { ...draft, connections: [...draft.connections, { zoneRef: picker.zoneRef, aRef: a, bRef: b, isActive: true }] });
    setPicker(p => ({ ...p, aRef: '', bRef: '' }));
    setNotice(`Connection ${label} approved in this draft. Save the layout to apply it.`);
  };

  const openActivation = (queue: SetupQueue) => { setTarget(queue); setDialogError(''); dialog.current?.showModal(); };
  const closeActivation = () => { dialog.current?.close(); setTarget(null); };
  const activate = async () => {
    if (!cfg || !target) return;
    const intent = `${target.id}:${cfg.layoutVersion}`;
    const key = activationKeys.current.get(intent) ?? crypto.randomUUID();
    activationKeys.current.set(intent, key); // a retry after a lost response replays the same intent
    setBusy(true); setDialogError('');
    try {
      const response = await fetch(`/api/v1/host/queues/${encodeURIComponent(target.id)}/enable-seating`, {
        method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
        body: JSON.stringify({ expectedLayoutVersion: cfg.layoutVersion, idempotencyKey: key }),
      });
      if (response.status === 401) { closeActivation(); setCfg(null); setDraft(null); router.replace('/login'); return; }
      if (response.ok) {
        setCfg(c => (c ? { ...c, queues: c.queues.map(q => (q.id === target.id ? { ...q, operationsMode: 'SEATING' } : q)) } : c));
        setNotice(`Seating is now enabled for ${target.name}.`);
        closeActivation();
        return;
      }
      const failure = await errorOf(response);
      if (failure.code === 'STALE_LAYOUT') {
        closeActivation();
        const latest = await fetchLatest();
        if (latest && !dirty) { setUncertainSave(false); setCfg(latest); setDraft(draftFrom(latest)); }
        setError('Seating was not enabled: the layout changed. Review the latest layout, then enable seating again.');
        return;
      }
      setDialogError(`Seating was not enabled: ${failure.message || 'the request was refused.'}`);
    } catch {
      setDialogError('Seating was not enabled: the service could not be reached. Try again.');
    } finally { setBusy(false); }
  };

  if (denied) return <p role="alert" className="mt-6">Floor configuration is not available to your account. An operator must grant configuration permission; it cannot be requested here.</p>;
  if (!cfg || !draft) {
    return <div className="mt-6">
      <p role="alert">{error}</p>
      <button type="button" className={`${button} mt-3`} onClick={reload} disabled={busy}>Retry</button>
    </div>;
  }

  const currentById = new Map(cfg.tables.map(t => [t.id, t]));
  const pickerTables = draft.tables.filter(t => t.zoneRef === picker.zoneRef && !t.archived && !draft.zones.find(z => z.ref === t.zoneRef)?.archived && t.inService && !currentById.get(t.ref)?.busy);
  const preview = pairPreview(draft, picker.aRef, picker.bRef);
  const pickerExists = draft.connections.some(c => c.isActive && ((c.aRef === picker.aRef && c.bRef === picker.bRef) || (c.aRef === picker.bRef && c.bRef === picker.aRef)));

  return <div className="mt-6 space-y-8">
    <p className="text-sm">Layout version {cfg.layoutVersion} · {dirty ? <strong>Unsaved changes</strong> : 'All changes saved'}</p>
    <p role="status" aria-live="polite" className="min-h-6 text-sm">{notice}</p>
    {error && <p role="alert" className="rounded border border-wine bg-white p-3">{error}</p>}

    {uncertainSave && <div className="rounded border border-wine p-4"><p>The server may already have saved this layout. Saving and seating activation are paused until the saved version is reviewed.</p><button type="button" className={`${button} mt-3`} disabled={busy} onClick={checkSavedLayout}>Check saved layout</button></div>}
    {stale && <section aria-labelledby="stale-heading" className="rounded border-2 border-wine bg-white p-4">
      <h2 id="stale-heading" className="text-xl font-semibold">The layout changed to version {stale.latest.layoutVersion}</h2>
      <p className="mt-2">Your edits are based on version {draft.baseVersion}. {uncertainSave ? 'The previous save outcome is unknown. Compare the saved version before continuing.' : 'Your edits have not been saved.'} Changes made since then:</p>
      {stale.changes.length ? <ul className="mt-2 list-disc pl-6">{stale.changes.map(c => <li key={c}>{c}</li>)}</ul> : <p className="mt-2">Only operational table states changed.</p>}
      <div className="mt-4 flex flex-wrap gap-3">
        {!uncertainSave && <button type="button" className={primary} onClick={() => applyLatest(true)}>Reapply my edits to version {stale.latest.layoutVersion}</button>}
        <button type="button" className={button} onClick={() => applyLatest(false)}>Discard my edits and load version {stale.latest.layoutVersion}</button>
      </div>
    </section>}
    {conflicts.length > 0 && <section aria-labelledby="conflict-heading" className="rounded border border-wine bg-white p-4">
      <h2 id="conflict-heading" className="font-semibold">Review before saving</h2>
      <ul className="mt-2 list-disc pl-6">{conflicts.map(c => <li key={c}>{c}</li>)}</ul>
    </section>}

    <section aria-labelledby="zones-heading">
      <h2 id="zones-heading" className="text-2xl font-semibold">Zones</h2>
      <p className="mt-2 text-sm">Active / In service pauses use temporarily and keeps connections. Archive hides an item while preserving history. Save changes to apply.</p>
      <label className="mt-3 flex min-h-11 items-center gap-2"><input type="checkbox" className="h-5 w-5" checked={showArchived} onChange={e => setShowArchived(e.target.checked)} />Show archived</label>
      <ul className="mt-3 space-y-3">
        {draft.zones.filter(z => showArchived || !z.archived).map(z => <li key={z.ref} className="flex flex-wrap items-end gap-4 rounded border border-ink/20 bg-white p-3">
          <label className="min-w-56 flex-1">Zone name<input className={field} value={z.name} onChange={e => update(d => ({ ...d, zones: d.zones.map(v => (v.ref === z.ref ? { ...v, name: e.target.value } : v)) }))} /></label>
          <label className="flex min-h-11 items-center gap-2"><input type="checkbox" className="h-5 w-5" checked={z.isActive} disabled={!!z.archived} onChange={e => setZoneActive(z.ref, e.target.checked)} aria-label={`${z.name.trim() || 'New zone'} active`} />Active</label>
          {z.archived && <span className="text-sm font-semibold">Archived</span>}
          {!isNew(z.ref) && <button type="button" className={button} disabled={busy || !!stale || cfg.tables.some(t => t.zoneId === z.ref && t.busy)} onClick={() => archiveZone(z.ref, !z.archived)}>{z.archived ? 'Restore zone' : 'Archive zone'}</button>}
          {isNew(z.ref) && <button type="button" className={button} disabled={draft.tables.some(t => t.zoneRef === z.ref)} onClick={() => removeNew(z.ref)}>Remove new zone</button>}
        </li>)}
      </ul>
      <button type="button" className={`${button} mt-3`} onClick={addZone} disabled={draft.zones.length >= 20}>Add zone</button>
    </section>

    <section aria-labelledby="tables-heading">
      <h2 id="tables-heading" className="text-2xl font-semibold">Tables</h2>
      <p className="mt-1 text-sm">Arrange tables on the map below, then Save layout. Select a table to adjust seats beside the map. Use Edit table details for its name or service status.</p>
      <FloorLayoutEditor archive={ref => archiveTable(ref, true)} setCapacity={(ref, capacity) => setTable(ref, { capacity })} isBusy={ref => !!currentById.get(ref)?.busy} add={addTable} save={save} canSave={!busy && !uncertainSave && dirty && problems.length === 0 && !stale} draft={draft} disabled={busy || !!stale} move={(ref, positionX, positionY) => setTable(ref, { positionX, positionY })} inspect={ref => {
        const row = document.getElementById(`setup-table-${ref}`);
        row?.scrollIntoView({ block: 'center', behavior: 'smooth' });
        row?.querySelector<HTMLInputElement>('input:not(:disabled)')?.focus({ preventScroll: true });
      }} />
      <ul className="mt-3 space-y-3">
        {draft.tables.filter(t => showArchived || (!t.archived && !draft.zones.find(z => z.ref === t.zoneRef)?.archived)).map(t => {
          const current = currentById.get(t.ref);
          const locked = !!current?.busy || !!t.archived;
          const label = t.code.trim() || 'new table';
          return <li id={`setup-table-${t.ref}`} key={t.ref} className="rounded border border-ink/20 bg-white p-3" aria-label={`Table ${label}`}>
            {current?.busy && <p className="mb-2 text-sm font-semibold">Busy ({current!.status.toLowerCase().replace('_', ' ')}): only the position can change until it is released.</p>}
            {draft.zones.find(z => z.ref === t.zoneRef)?.archived && <p className="mb-2 text-sm">Its zone is archived; restore the zone to return this table to the working floor.</p>}
            {t.archived && <p className="mb-2 text-sm font-semibold">Archived</p>}
            {!isNew(t.ref) && <button type="button" className={`${button} mb-3`} disabled={busy || !!stale || !!current?.busy || (!t.archived && !!draft.zones.find(z => z.ref === t.zoneRef)?.archived)} onClick={() => archiveTable(t.ref, !t.archived)}>{t.archived ? 'Restore table' : 'Archive table'}</button>}
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <label>Code<input className={field} value={t.code} disabled={locked} onChange={e => setTable(t.ref, { code: e.target.value })} aria-label={`Code for ${label}`} /></label>
              <label>Zone<select className={field} value={t.zoneRef} disabled={locked || !!current?.zoneLocked} onChange={e => update(d => retireEdges({ ...d, tables: d.tables.map(v => (v.ref === t.ref ? { ...v, zoneRef: e.target.value } : v)) }, c => c.aRef === t.ref || c.bRef === t.ref))} aria-label={`Zone for ${label}`}>
                {draft.zones.map(z => <option key={z.ref} value={z.ref}>{zoneName(z.ref)}</option>)}
              </select></label>
              <label>Seats<input className={field} type="number" inputMode="numeric" min={1} max={8} step={1} value={Number.isNaN(t.capacity) ? '' : t.capacity} disabled={locked} onChange={e => setTable(t.ref, { capacity: e.target.value === '' ? NaN : Number(e.target.value) })} aria-label={`Seats for ${label}`} /></label>
              <label className="flex min-h-11 items-center gap-2 self-end"><input type="checkbox" className="h-5 w-5" checked={t.inService} disabled={locked} onChange={e => setService(t.ref, e.target.checked)} aria-label={`${label} in service`} />In service</label>
            </div>
            <details className="mt-3">
              <summary className="cursor-pointer py-2 text-sm font-semibold text-wine">Advanced position</summary>
              <div className="grid gap-3 sm:grid-cols-2">
              <label>Position X<input className={field} type="number" min={0} max={100} step="any" value={Number.isNaN(t.positionX) ? '' : t.positionX} onChange={e => setTable(t.ref, { positionX: e.target.value === '' ? NaN : Number(e.target.value) })} aria-label={`Position X for ${label}`} /></label>
              <label>Position Y<input className={field} type="number" min={0} max={100} step="any" value={Number.isNaN(t.positionY) ? '' : t.positionY} onChange={e => setTable(t.ref, { positionY: e.target.value === '' ? NaN : Number(e.target.value) })} aria-label={`Position Y for ${label}`} /></label>
              </div>
            </details>
            {current?.zoneLocked && !locked && <p className="mt-2 text-sm">Zone is fixed because this table has seating or connection history.</p>}
            {isNew(t.ref) && <button type="button" className={`${button} mt-3`} onClick={() => removeNew(t.ref)}>Remove new table {label}</button>}
          </li>;
        })}
      </ul>
      <button type="button" className={`${button} mt-3`} onClick={() => addTable()} disabled={!draft.zones.some(z => !z.archived) || draft.tables.length >= 200}>Add table</button>
    </section>

    <section aria-labelledby="connections-heading">
      <h2 id="connections-heading" className="text-2xl font-semibold">Approved connections</h2>
      <p className="mt-1 text-sm">Only explicitly approved pairs in the same zone can be combined for one party. Uncheck to retire a connection; history is kept.</p>
      {draft.connections.length === 0 ? <p className="mt-3">No connections. Tables can still be used on their own.</p> : <ul className="mt-3 space-y-2">
        {draft.connections.map(c => {
          const p = pairPreview(draft, c.aRef, c.bRef);
          const name = [tableCode(c.aRef), tableCode(c.bRef)].sort(byCode).join(' + ');
          const fresh = !cfg.connections.some(v => (v.tableLowId === c.aRef && v.tableHighId === c.bRef) || (v.tableLowId === c.bRef && v.tableHighId === c.aRef));
          return <li key={`${c.aRef}|${c.bRef}`} className="flex flex-wrap items-center gap-4 rounded border border-ink/20 bg-white p-3">
            <label className="flex min-h-11 items-center gap-2"><input type="checkbox" className="h-5 w-5" checked={c.isActive} disabled={fresh} onChange={e => update(d => ({ ...d, connections: d.connections.map(v => (v === c ? { ...v, isActive: e.target.checked } : v)) }))} aria-label={`${name} approved`} />
              {name} · {p?.seats ?? '?'} seats · {zoneName(c.zoneRef)}{fresh ? ' (new)' : ''}</label>
            {fresh && <button type="button" className={button} onClick={() => update(d => ({ ...d, connections: d.connections.filter(v => v !== c) }))}>Remove new connection {name}</button>}
          </li>;
        })}
      </ul>}
      <fieldset className="mt-4 rounded border border-ink/20 bg-white p-3">
        <legend className="px-1 font-semibold">Approve a connection</legend>
        <div className="grid gap-3 sm:grid-cols-3">
          <label>Connection zone<select className={field} value={picker.zoneRef} onChange={e => setPicker({ zoneRef: e.target.value, aRef: '', bRef: '' })}>
            <option value="">Choose a zone</option>
            {draft.zones.filter(z => z.isActive && !z.archived).map(z => <option key={z.ref} value={z.ref}>{zoneName(z.ref)}</option>)}
          </select></label>
          <label>First table<select className={field} value={picker.aRef} disabled={!picker.zoneRef} onChange={e => setPicker(p => ({ ...p, aRef: e.target.value }))}>
            <option value="">Choose a table</option>
            {pickerTables.map(t => <option key={t.ref} value={t.ref}>{t.code.trim()} ({t.capacity} seats)</option>)}
          </select></label>
          <label>Second table<select className={field} value={picker.bRef} disabled={!picker.zoneRef} onChange={e => setPicker(p => ({ ...p, bRef: e.target.value }))}>
            <option value="">Choose a table</option>
            {pickerTables.filter(t => t.ref !== picker.aRef).map(t => <option key={t.ref} value={t.ref}>{t.code.trim()} ({t.capacity} seats)</option>)}
          </select></label>
        </div>
        <p className="mt-2" aria-live="polite">{preview ? `${preview.label} · ${preview.seats} seats when combined${pickerExists ? ' (already approved)' : ''}` : 'Choose two in-service tables in the same zone.'}</p>
        <button type="button" className={`${button} mt-2`} onClick={approvePair} disabled={!preview || pickerExists}>Approve connection</button>
      </fieldset>
    </section>

    <section aria-labelledby="save-heading" className="rounded border border-ink/20 bg-white p-4">
      <h2 id="save-heading" className="text-xl font-semibold">Save layout</h2>
      {problems.length > 0 && <div role="alert" className="mt-2"><p>Fix these before saving:</p><ul className="list-disc pl-6">{problems.map(p => <li key={p}>{p}</li>)}</ul></div>}
      <p className="mt-2 text-sm">Saving never enables seating. The server rechecks busy tables and permissions.</p>
      <div className="mt-3 flex flex-wrap gap-3">
        <button type="button" className={primary} onClick={save} disabled={busy || uncertainSave || !dirty || problems.length > 0 || !!stale}>Save layout</button>
        <button type="button" className={button} onClick={() => { setDraft(draftFrom(cfg)); setConflicts([]); setNotice('Unsaved changes were discarded.'); }} disabled={busy || !dirty}>Discard changes</button>
        <button type="button" className={button} onClick={() => { if (!dirty || window.confirm('Reload the saved layout? Your unsaved changes will be lost.')) reload(); }} disabled={busy}>Reload saved layout</button>
      </div>
    </section>

    <section aria-labelledby="activation-heading">
      <h2 id="activation-heading" className="text-2xl font-semibold">Seating activation</h2>
      <p className="mt-1 text-sm">Enabling seating is a separate, explicit step for each queue you are assigned to. Save or discard layout changes first.</p>
      {cfg.queues.length === 0 ? <p className="mt-3">You are not assigned to a queue in this restaurant.</p> : <ul className="mt-3 space-y-2">
        {cfg.queues.map(q => <li key={q.id} className="flex flex-wrap items-center gap-4 rounded border border-ink/20 bg-white p-3">
          <span>{q.name}: {q.operationsMode === 'SEATING' ? 'seating enabled' : 'manual calling'}</span>
          {q.operationsMode === 'MANUAL' && <button type="button" className={button} disabled={busy || uncertainSave || dirty || !!stale} onClick={() => openActivation(q)}>Enable seating for {q.name}…</button>}
        </li>)}
      </ul>}
    </section>

    <dialog ref={dialog} aria-labelledby="activation-title" className="max-w-lg rounded border border-wine p-6 backdrop:bg-ink/40" onClose={() => setTarget(null)}>
      {target && <>
        <h2 id="activation-title" className="text-xl font-semibold">Enable seating for {target.name}?</h2>
        <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-3">
          <dt className="font-semibold">Restaurant</dt><dd>{cfg.restaurantName}</dd>
          <dt className="font-semibold">Queue</dt><dd>{target.name}</dd>
          <dt className="font-semibold">Layout</dt><dd>version {cfg.layoutVersion}</dd>
        </dl>
        <p className="mt-3">This changes the queue from manual calling to SEATING: Hosts call parties by holding approved tables for five minutes. It cannot be switched back from the web. Waiting tickets keep their order; a currently called ticket must be completed first.</p>
        {dialogError && <p role="alert" className="mt-3 font-semibold">{dialogError}</p>}
        <div className="mt-4 flex flex-wrap gap-3">
          <button type="button" className={primary} onClick={activate} disabled={busy}>Enable seating</button>
          <button type="button" className={button} onClick={closeActivation}>Cancel</button>
        </div>
      </>}
    </dialog>
  </div>;
}
