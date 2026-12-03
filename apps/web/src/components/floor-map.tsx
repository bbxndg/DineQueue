'use client';

import { useEffect, useRef, useState } from 'react';
import { TableChairs } from '@/components/table-chairs';
import type { FloorTable, FloorZone } from '@/lib/floor';

export function FloorMap({ zone, chosen, writing, select, showList }: {
  zone: FloorZone; chosen: FloorTable[]; writing: boolean;
  select: (table: FloorTable) => void; showList: () => void;
}) {
  const map = useRef<HTMLDivElement>(null);
  const [overlaps, setOverlaps] = useState(false);
  const [size, setSize] = useState({ width: 0, height: 0 });
  useEffect(() => {
    const element = map.current;
    if (!element) return;
    // Measure actual card sizes: long labels, fonts and viewport changes can
    // create overlaps even when saved centers differ. Never move saved tables.
    const measure = () => {
      setSize(previous => previous.width === element.clientWidth && previous.height === element.clientHeight
        ? previous : { width: element.clientWidth, height: element.clientHeight });
      const rects = [...element.querySelectorAll('button')].map(button => button.getBoundingClientRect());
      setOverlaps(rects.some((a, i) => rects.slice(i + 1).some(b =>
        Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 &&
        Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1)));
    };
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    element.querySelectorAll('button').forEach(button => observer.observe(button));
    const frame = requestAnimationFrame(measure);
    return () => { cancelAnimationFrame(frame); observer.disconnect(); };
  }, [zone.tables]);

  // Match the cards' CSS clamp without shifting existing interior positions.
  const x = (value: number) => Math.max(72, Math.min(size.width - 72, size.width * value / 100));
  const y = (value: number) => Math.max(78, Math.min(size.height - 78, size.height * value / 100));

  const mapHeight = Math.max(288, Math.ceil(zone.tables.length / 4) * 144 + 108);

  return <div className="grid min-w-0 gap-3">
    {overlaps && <div className="rounded-lg border border-wine/30 bg-white p-3">
      <p>Some tables overlap in Map view. Use List view to select each table, or adjust their positions in Floor setup.</p>
      <button type="button" onClick={showList} className="action-button-secondary">Use List view</button>
    </div>}
    <div className="max-w-full overflow-x-auto rounded-2xl border border-wine/20">
    <div ref={map} style={{ height: mapHeight, minWidth: zone.tables.length > 8 ? 640 : undefined }} className="relative bg-white" aria-label={`${zone.name} table map`}>
      {/* Line endpoints use the same clamped pixel centers as the cards. */}
      <svg className="pointer-events-none absolute inset-0 h-full w-full" aria-hidden="true">
        {size.width > 0 && zone.connections.map(edge => {
          const a = zone.tables.find(t => t.id === edge.tableIds[0])!;
          const b = zone.tables.find(t => t.id === edge.tableIds[1])!;
          return <line key={edge.tableIds.join(':')} x1={x(a.positionX)} y1={y(a.positionY)} x2={x(b.positionX)} y2={y(b.positionY)} stroke="#8b7272" strokeWidth="1.5" strokeDasharray="6 4" />;
        })}
      </svg>
      {zone.tables.map(table => {
        const status = table.status.toLowerCase().replaceAll('_', ' ');
        return <button key={table.id} aria-label={`${table.code}, ${table.capacity} seats, ${status}`} aria-pressed={chosen.some(t => t.id === table.id)}
          disabled={writing || !zone.isActive || table.status !== 'AVAILABLE'} onClick={() => select(table)}
          style={{ left: `clamp(72px, ${table.positionX}%, calc(100% - 72px))`, top: `clamp(78px, ${table.positionY}%, calc(100% - 78px))` }}
          className="absolute grid min-h-24 w-24 -translate-x-1/2 -translate-y-1/2 content-center rounded-xl border border-wine/40 bg-paper p-2 text-sm shadow-sm aria-pressed:bg-wine aria-pressed:text-white disabled:bg-gray-100 disabled:text-gray-600 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-wine">
          <TableChairs capacity={table.capacity} />
          <strong className="text-lg">{table.code}</strong><span>{table.capacity} seats</span><span className="capitalize">{status}</span>
        </button>;
      })}
    </div>
    </div>
  </div>;
}
