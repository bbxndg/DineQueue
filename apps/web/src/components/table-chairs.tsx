/** Decorative top-view chairs; the table button already announces capacity. */
export function TableChairs({ capacity }: { capacity: number }) {
  const left = Math.ceil(capacity / 2), right = Math.floor(capacity / 2);
  return <span aria-hidden="true" className="pointer-events-none absolute inset-0">
    {(['left', 'right'] as const).flatMap(side => {
      const count = side === 'left' ? left : right;
      return Array.from({ length: count }, (_, i) => <svg key={`${side}-${i}`} viewBox="0 0 14 18"
        className="absolute h-4 w-3 -translate-y-1/2"
        style={{ top: `${(i + 1) / (count + 1) * 100}%`, [side]: -16, transform: side === 'right' ? 'rotate(180deg)' : undefined }}>
        <rect x="3" y="3" width="9" height="12" rx="3" fill="#f2e4df" stroke="#ac7d83" />
        <path d="M3 2H2v14h1" stroke="#86565f" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
      </svg>);
    })}
  </span>;
}
