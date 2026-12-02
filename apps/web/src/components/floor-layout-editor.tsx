'use client';
import { useEffect, useId, useRef, useState, type PointerEvent, type KeyboardEvent } from 'react';
import type { Draft, DraftTable } from '@/lib/floor-setup';
import { TableChairs } from '@/components/table-chairs';

type Drag = { ref: string; pointer: number; x: number; y: number; clientX: number; clientY: number; offsetX: number; offsetY: number; moved: boolean };
const clamp = (n: number) => Math.max(0, Math.min(100, n));
const coordinate = (n: number) => Number.isFinite(n) ? clamp(n) : 50;
export function FloorLayoutEditor({ draft, disabled, move, inspect, add, save, canSave, setCapacity, isBusy, archive }: {
  draft: Draft; disabled: boolean; archive: (ref: string) => void; add: (zoneRef: string) => string | undefined; setCapacity: (ref: string, capacity: number) => void; isBusy: (ref: string) => boolean; save: () => void; canSave: boolean; move: (ref: string, x: number, y: number) => void; inspect: (ref: string) => void;
}) {
  const [zoneRef, setZoneRef] = useState('');
  const [selectedRef, setSelectedRef] = useState('');
  const [snap, setSnap] = useState(true);
  const [message, setMessage] = useState('');
  const [size, setSize] = useState({ width: 0, height: 0 });
  const map = useRef<HTMLDivElement>(null), drag = useRef<Drag | null>(null), suppressClick = useRef(false);
  const help = useId();
  const zones = draft.zones.filter(z => !z.archived);
  const zone = zones.find(z => z.ref === zoneRef) ?? zones[0];
  const tables = draft.tables.filter(t => t.zoneRef === zone?.ref && !t.archived);
  const selected = tables.find(t => t.ref === selectedRef);
  const height = Math.max(320, Math.ceil(tables.length / 4) * 144 + 108);
  useEffect(() => {
    const el = map.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setSize({ width: el.clientWidth, height: el.clientHeight }));
    observer.observe(el);
    return () => observer.disconnect();
  }, [zone?.ref]);
  const x = (n: number) => Math.max(72, Math.min(size.width - 72, size.width * coordinate(n) / 100));
  const y = (n: number) => Math.max(78, Math.min(size.height - 78, size.height * coordinate(n) / 100));
  const point = (value: number, length: number, inset: number) => {
    const raw = value <= inset ? 0 : value >= length - inset ? 100 : value / length * 100;
    return clamp(snap ? Math.round(raw / 5) * 5 : Math.round(raw * 10) / 10);
  };
  function start(event: PointerEvent<HTMLButtonElement>, table: DraftTable) {
    if (disabled || !event.isPrimary || event.button !== 0) return;
    const rect = event.currentTarget.getBoundingClientRect();
    setSelectedRef(table.ref);
    drag.current = { ref: table.ref, pointer: event.pointerId, x: table.positionX, y: table.positionY, clientX: event.clientX, clientY: event.clientY, offsetX: event.clientX - rect.x - rect.width / 2, offsetY: event.clientY - rect.y - rect.height / 2, moved: false };
    event.currentTarget.setPointerCapture(event.pointerId);
  }
  function change(event: PointerEvent<HTMLButtonElement>) {
    const current = drag.current, rect = map.current?.getBoundingClientRect();
    if (disabled || !current || current.pointer !== event.pointerId || !rect) return;
    if (!current.moved && Math.hypot(event.clientX - current.clientX, event.clientY - current.clientY) < 4) return;
    current.moved = true;
    move(current.ref, point(event.clientX - rect.left - current.offsetX, rect.width, 72), point(event.clientY - rect.top - current.offsetY, rect.height, 78));
  }
  function finish(event: PointerEvent<HTMLButtonElement>, cancel = false) {
    const current = drag.current;
    if (!current || current.pointer !== event.pointerId) return;
    if (cancel) move(current.ref, current.x, current.y);
    suppressClick.current = current.moved;
    drag.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    if (current.moved) setMessage(cancel ? 'Move cancelled.' : 'Table moved. Save layout to keep this change.');
  }
  function keyboard(event: KeyboardEvent<HTMLButtonElement>, table: DraftTable) {
    if (event.key === 'Escape' && drag.current) {
      const current = drag.current; move(current.ref, current.x, current.y); drag.current = null;
      if (event.currentTarget.hasPointerCapture(current.pointer)) event.currentTarget.releasePointerCapture(current.pointer);
      setMessage('Move cancelled.'); return;
    }
    const direction: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
    if (disabled || !direction[event.key]) return;
    event.preventDefault();
    const [dx, dy] = direction[event.key], step = event.shiftKey ? 10 : snap ? 5 : 1;
    setSelectedRef(table.ref);
    move(table.ref, clamp(coordinate(table.positionX) + dx * step), clamp(coordinate(table.positionY) + dy * step));
    setMessage(`${table.code || 'Table'} moved. Save layout to keep this change.`);
  }
  if (!zone) return <p className="mt-3">Add or restore a zone to start arranging tables.</p>;
  return <section aria-label="Visual floor editor" className="mt-4 grid min-w-0 gap-4">
    <div className="flex flex-wrap items-end gap-4">
      <label className="grid min-w-0 gap-1 font-semibold">Layout zone<select className="min-h-11 max-w-full rounded border border-wine/30 bg-white px-3" value={zone.ref} onChange={e => { setZoneRef(e.target.value); setSelectedRef(''); setMessage(''); }}>
        {zones.map(z => <option key={z.ref} value={z.ref}>{z.name.trim() || 'Unnamed zone'}</option>)}
      </select></label>
      <label className="flex min-h-11 items-center gap-2"><input type="checkbox" checked={snap} onChange={e => setSnap(e.target.checked)} className="h-5 w-5" />Snap to grid</label>
      <button type="button" className="action-button-secondary" disabled={disabled || draft.tables.length >= 200} onClick={() => { const ref = add(zone.ref); if (ref) { setSelectedRef(ref); setMessage('Table added. Choose its seats below, then Save changes.'); } }}>Add table here</button>
      <button type="button" className="action-button" disabled={!canSave} onClick={save}>Save changes</button>
    </div>
    {selected && <section aria-label="Selected table settings" className="flex flex-wrap items-center gap-4 rounded-xl border border-wine/25 bg-white p-4">
      <p className="font-semibold">Selected: {selected.code || 'New table'}</p>
      <label className="flex items-center gap-3 font-semibold">Seats for selected table
        <select className="min-h-11 rounded-lg border border-wine/30 bg-white px-3" value={Number.isInteger(selected.capacity) ? selected.capacity : ''} disabled={disabled || isBusy(selected.ref)}
          onChange={e => setCapacity(selected.ref, Number(e.target.value))}>
          {!Number.isInteger(selected.capacity) && <option value="" disabled>Choose seats</option>}
          {Array.from({ length: 8 }, (_, i) => i + 1).map(n => <option key={n} value={n}>{n} {n === 1 ? 'seat' : 'seats'}</option>)}
        </select>
      </label>
      <button type="button" className="action-button-secondary" onClick={() => inspect(selected.ref)}>Edit table details</button>
      {!selected.ref.startsWith('new:') && <button type="button" className="action-button-secondary" disabled={disabled || isBusy(selected.ref)} onClick={() => archive(selected.ref)}>Archive table</button>}
      {isBusy(selected.ref) && <p className="w-full text-sm">This table is busy. Seats can be changed after it is released.</p>}
      <p className="w-full text-sm">Changes are saved only when you choose Save changes.</p>
    </section>}
    <p id={help} className="text-sm">Drag tables to arrange this zone. You can also focus a table and use arrow keys; hold Shift for larger steps. Moving never approves a new connection. Save layout when finished.</p>
    <div className="max-w-full overflow-x-auto rounded-xl border border-wine/25">
      <div ref={map} aria-label="Editable floor map" className="relative bg-white" style={{ height, minWidth: tables.length > 8 ? 640 : undefined, backgroundImage: 'linear-gradient(#6c17280c 1px, transparent 1px),linear-gradient(90deg,#6c17280c 1px, transparent 1px)', backgroundSize: '5% 5%' }}>
        <svg aria-hidden="true" className="pointer-events-none absolute inset-0 h-full w-full">
          {size.width > 0 && draft.connections.filter(c => zone.isActive && c.zoneRef === zone.ref && c.isActive && tables.some(t => t.ref === c.aRef && t.inService) && tables.some(t => t.ref === c.bRef && t.inService)).map(c => {
            const a = tables.find(t => t.ref === c.aRef), b = tables.find(t => t.ref === c.bRef);
            return a && b ? <line key={`${c.aRef}:${c.bRef}`} x1={x(a.positionX)} y1={y(a.positionY)} x2={x(b.positionX)} y2={y(b.positionY)} stroke="#8b7272" strokeWidth="1.5" strokeDasharray="6 4" /> : null;
          })}
        </svg>
        {tables.map(table => <button key={table.ref} type="button" disabled={disabled} aria-label={`Move table ${table.code.trim() || 'new table'}`} aria-pressed={selected?.ref === table.ref} aria-describedby={help}
          onPointerDown={e => start(e, table)} onPointerMove={change} onPointerUp={e => finish(e)} onPointerCancel={e => finish(e, true)} onLostPointerCapture={e => { if (drag.current) finish(e, true); }} onKeyDown={e => keyboard(e, table)}
          onClick={() => { if (suppressClick.current) { suppressClick.current = false; return; } setSelectedRef(table.ref); }}
          className="absolute grid min-h-24 w-24 -translate-x-1/2 -translate-y-1/2 touch-none content-center rounded-xl border border-wine/40 bg-paper p-2 text-sm shadow-sm aria-pressed:z-10 aria-pressed:bg-wine aria-pressed:text-white focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-wine disabled:opacity-60"
          style={{ left: `clamp(72px, ${coordinate(table.positionX)}%, calc(100% - 72px))`, top: `clamp(78px, ${coordinate(table.positionY)}%, calc(100% - 78px))`, cursor: disabled ? 'not-allowed' : 'grab' }}>
          <TableChairs capacity={Number.isInteger(table.capacity) && table.capacity > 0 && table.capacity <= 8 ? table.capacity : 0} />
          <strong>{table.code.trim() || 'New table'}</strong><span>{table.capacity || '—'} seats</span><span>{table.inService && zone.isActive ? 'In service' : 'Temporarily paused'}</span>
        </button>)}
        {!tables.length && <p className="p-5 text-sm">No tables in this zone yet. Use Add table here above.</p>}
      </div>
    </div>
    <div className="flex flex-wrap items-center gap-3">
      <p className="text-sm">{selected ? `Selected: ${selected.code || 'New table'}` : 'Select a table to highlight it or drag to move it.'}</p>
    </div>
    <p role="status" aria-live="polite" className="min-h-6 text-sm">{message}</p>
  </section>;
}
