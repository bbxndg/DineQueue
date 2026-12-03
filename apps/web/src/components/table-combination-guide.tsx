'use client';

import { useId, useRef } from 'react';

function Example({ kind, caption }: { kind: 'pair' | 'corner' | 'apart' | 'straight'; caption: string }) {
  const allowed = kind === 'pair' || kind === 'corner';
  const color = allowed ? '#356345' : '#9b2435';
  const nodes = kind === 'corner' ? [[42, 32, 'A'], [142, 32, 'B'], [42, 98, 'D']]
    : kind === 'pair' ? [[62, 65, 'A'], [162, 65, 'B']]
    : kind === 'apart' ? [[35, 65, 'A'], [195, 65, 'C']]
    : [[35, 65, 'A'], [115, 65, 'B'], [195, 65, 'C']];
  return <figure className="rounded-xl border border-wine/20 bg-paper p-3">
    <svg viewBox="0 0 230 130" role="img" aria-label={caption} className="h-32 w-full">
      {kind !== 'apart' && nodes.slice(1).map((node, i) => {
        const from = kind === 'corner' ? nodes[0] : nodes[i];
        return <line key={i} x1={from[0]} y1={from[1]} x2={node[0]} y2={node[1]} stroke={color} strokeWidth="2" strokeDasharray="5 4" />;
      })}
      {nodes.map(([x, y, name]) => <g key={name}>
        <rect x={Number(x) - 22} y={Number(y) - 20} width="44" height="40" rx="8" fill="white" stroke={color} strokeWidth="2" />
        <text x={x} y={Number(y) + 5} textAnchor="middle" fill={color} fontSize="16" fontWeight="600">{name}</text>
      </g>)}
    </svg>
    <figcaption className="text-sm font-semibold" style={{ color }}>{caption}</figcaption>
  </figure>;
}

export function TableCombinationGuide() {
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useId();
  return <>
    <button type="button" onClick={() => dialog.current?.showModal()} className="action-button-secondary">Note: Combining tables</button>
    <dialog ref={dialog} aria-labelledby={title} className="m-auto max-h-[90dvh] w-[calc(100%_-_2rem)] max-w-2xl overflow-y-auto rounded-2xl border border-wine/20 bg-white p-5 text-ink shadow-xl backdrop:bg-ink/50 sm:p-7">
      <div className="sticky top-0 z-10 flex items-start justify-between gap-4 bg-white pb-3">
        <h2 id={title} className="text-2xl font-semibold">How to combine tables</h2>
        <button type="button" onClick={() => dialog.current?.close()} className="action-button-secondary shrink-0 whitespace-nowrap" autoFocus>Close</button>
      </div>
      <p className="mt-4 leading-relaxed">Choose up to three Available tables in the same zone. For a combined group, follow the dashed connections between neighboring tables.</p>
      <div className="mt-5 grid gap-3 sm:grid-cols-2">
        <Example kind="pair" caption="Allowed: connected pair" />
        <Example kind="corner" caption="Allowed: L-shaped group" />
        <Example kind="apart" caption="Not allowed: separate tables" />
        <Example kind="straight" caption="Not allowed: three in a line" />
      </div>
      <p className="mt-4 text-sm leading-relaxed">Do not skip a table to connect two others. Nearby tables without a dashed connection cannot be combined. Selecting tables only previews a match; they are held after you confirm Call &amp; Hold.</p>
    </dialog>
  </>;
}
