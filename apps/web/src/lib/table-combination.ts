import type { FloorTable, FloorZone } from './floor';

/** Advisory validation of the selected subgraph; the API remains authoritative. */
export function combinationProblem(tables: FloorTable[], zone: FloorZone | undefined): string | null {
  if (tables.length < 2) return null;
  if (tables.length > 3) return 'Select at most three tables in the same zone.';
  if (!zone || tables.some(table => !zone.tables.some(t => t.id === table.id))) return 'Choose tables in the same zone.';
  const selected = new Set(tables.map(t => t.id));
  const reached = new Set([tables[0].id]);
  for (let i = 0; i < tables.length; i++) {
    for (const { tableIds: [a, b] } of zone.connections) {
      if (!selected.has(a) || !selected.has(b)) continue;
      if (reached.has(a)) reached.add(b);
      if (reached.has(b)) reached.add(a);
    }
  }
  if (reached.size !== tables.length) return 'These tables are not connected. Select neighboring tables joined by dashed lines; do not skip a table between them.';
  if (tables.length === 3) {
    const [a, b, c] = tables;
    const dx = b.positionX - a.positionX, dy = b.positionY - a.positionY;
    const ex = c.positionX - a.positionX, ey = c.positionY - a.positionY;
    const scale = Math.hypot(dx, dy) * Math.hypot(ex, ey);
    if (scale === 0 || Math.abs(dx * ey - dy * ex) <= 1e-6 * scale) {
      return 'Three tables in a straight line cannot be combined. Choose a connected pair or an L-shaped group instead.';
    }
  }
  return null;
}
