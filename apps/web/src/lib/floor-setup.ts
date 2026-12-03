// F-19 floor setup client model. The server is authoritative for permissions,
// busy state and validation; these helpers only shape requests, preview errors
// and keep local edits explicit during stale-layout reconciliation.

export type SetupZone = { archived?: boolean; id: string; name: string; isActive: boolean };
export type SetupTable = { archived?: boolean;
  id: string; zoneId: string; code: string; capacity: number; status: string; inService: boolean;
  busy: boolean; zoneLocked: boolean; positionX: number; positionY: number; version: number;
};
export type SetupConnection = { zoneId: string; tableLowId: string; tableHighId: string; isActive: boolean };
export type SetupQueue = { id: string; name: string; operationsMode: 'MANUAL' | 'SEATING'; isActive: boolean };
export type CreatedKeys = { zones: { key: string; id: string }[]; tables: { key: string; id: string }[] };
export type FloorConfiguration = {
  restaurantId: string; restaurantName: string; timezone: string; layoutVersion: number;
  zones: SetupZone[]; tables: SetupTable[]; connections: SetupConnection[]; queues: SetupQueue[]; created?: CreatedKeys;
};
export type ConfigurableRestaurant = { id: string; name: string; timezone: string };

const record = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const positive = (v: unknown): v is number => Number.isSafeInteger(v) && (v as number) > 0;
const coordinate = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 100;
const statuses = ['AVAILABLE', 'HELD', 'OCCUPIED', 'DIRTY', 'CLEANING', 'OUT_OF_SERVICE'];

// A malformed response is never turned into a believable empty floor.
export function parseConfiguration(value: unknown, restaurantId: string): FloorConfiguration {
  const invalid = (): never => { throw new Error('Invalid floor configuration response'); };
  if (!record(value) || value.restaurantId !== restaurantId || typeof value.restaurantName !== 'string'
    || typeof value.timezone !== 'string' || !positive(value.layoutVersion) || !Array.isArray(value.zones)
    || !Array.isArray(value.tables) || !Array.isArray(value.connections) || !Array.isArray(value.queues)) return invalid();
  const zoneIds = new Set<string>();
  for (const z of value.zones) {
    if (!record(z) || typeof z.id !== 'string' || zoneIds.has(z.id) || typeof z.name !== 'string' || typeof z.isActive !== 'boolean' || (z.archived !== undefined && typeof z.archived !== 'boolean')) invalid();
    zoneIds.add((z as SetupZone).id);
  }
  const tables = new Map<string, SetupTable>();
  for (const t of value.tables) {
    if (!record(t) || typeof t.id !== 'string' || tables.has(t.id) || !zoneIds.has(String(t.zoneId)) || typeof t.code !== 'string'
      || !positive(t.capacity) || (t.capacity as number) > 8 || !statuses.includes(String(t.status)) || typeof t.inService !== 'boolean'
      || (t.archived !== undefined && typeof t.archived !== 'boolean') || typeof t.busy !== 'boolean' || typeof t.zoneLocked !== 'boolean' || !coordinate(t.positionX) || !coordinate(t.positionY)
      || !positive(t.version)) invalid();
    tables.set((t as SetupTable).id, t as SetupTable);
  }
  const pairs = new Set<string>();
  for (const c of value.connections) {
    if (!record(c) || typeof c.tableLowId !== 'string' || typeof c.tableHighId !== 'string' || c.tableLowId >= c.tableHighId
      || !tables.has(c.tableLowId) || !tables.has(c.tableHighId) || !zoneIds.has(String(c.zoneId))
      || typeof c.isActive !== 'boolean' || pairs.has(`${c.tableLowId}:${c.tableHighId}`)) invalid();
    pairs.add(`${c.tableLowId}:${c.tableHighId}`);
  }
  for (const q of value.queues) {
    if (!record(q) || typeof q.id !== 'string' || typeof q.name !== 'string' || !['MANUAL', 'SEATING'].includes(String(q.operationsMode))
      || typeof q.isActive !== 'boolean') invalid();
  }
  return value as FloorConfiguration;
}

export function parseRestaurants(value: unknown): ConfigurableRestaurant[] {
  if (!record(value) || !Array.isArray(value.restaurants)) throw new Error('Invalid restaurant list');
  for (const r of value.restaurants) {
    if (!record(r) || typeof r.id !== 'string' || typeof r.name !== 'string' || typeof r.timezone !== 'string') throw new Error('Invalid restaurant list');
  }
  return value.restaurants as ConfigurableRestaurant[];
}

// Draft rows use `ref`: the UUID of an existing row, or `new:<key>` for a new one.
export type DraftZone = { archived?: boolean; ref: string; name: string; isActive: boolean };
export type DraftTable = { archived?: boolean; ref: string; zoneRef: string; code: string; capacity: number; inService: boolean; positionX: number; positionY: number };
export type DraftConnection = { zoneRef: string; aRef: string; bRef: string; isActive: boolean };
export type Draft = { baseVersion: number; zones: DraftZone[]; tables: DraftTable[]; connections: DraftConnection[] };

export const isNew = (ref: string) => ref.startsWith('new:');
const keyOf = (ref: string) => ref.slice(4);
const refBody = (ref: string) => (isNew(ref) ? { key: keyOf(ref) } : { id: ref });

export function draftFrom(cfg: FloorConfiguration): Draft {
  return {
    baseVersion: cfg.layoutVersion,
    zones: cfg.zones.map(z => ({ ref: z.id, archived: !!z.archived, name: z.name, isActive: z.isActive })),
    tables: cfg.tables.map(t => ({ ref: t.id, archived: !!t.archived, zoneRef: t.zoneId, code: t.code, capacity: t.capacity, inService: t.inService, positionX: t.positionX, positionY: t.positionY })),
    connections: cfg.connections.map(c => ({ zoneRef: c.zoneId, aRef: c.tableLowId, bRef: c.tableHighId, isActive: c.isActive })),
  };
}

/** Exact PUT body: {expectedLayoutVersion, zones, tables, connections}. */
export function toRequest(draft: Draft) {
  return {
    expectedLayoutVersion: draft.baseVersion,
    zones: draft.zones.map(z => ({ ...(isNew(z.ref) ? { key: keyOf(z.ref) } : { id: z.ref }), archived: !!z.archived, name: z.name.trim(), isActive: z.isActive })),
    tables: draft.tables.map(t => ({
      ...(isNew(t.ref) ? { key: keyOf(t.ref) } : { id: t.ref }), zoneRef: refBody(t.zoneRef), code: t.code.trim(), capacity: t.capacity,
      archived: !!t.archived, inService: t.inService, positionX: t.positionX, positionY: t.positionY,
    })),
    connections: draft.connections.map(c => ({ zoneRef: refBody(c.zoneRef), tableARef: refBody(c.aRef), tableBRef: refBody(c.bRef), isActive: c.isActive })),
  };
}

export function isDirty(draft: Draft, cfg: FloorConfiguration) {
  return JSON.stringify(toRequest(draft)) !== JSON.stringify(toRequest(draftFrom(cfg)));
}

/** Next unused request-local key, e.g. `table-3`. Keys match [a-z][a-z0-9-]{0,31}. */
export function nextKey(prefix: 'zone' | 'table', draft: Draft) {
  const used = new Set([...draft.zones.map(z => z.ref), ...draft.tables.map(t => t.ref)]);
  for (let i = 1; ; i++) if (!used.has(`new:${prefix}-${i}`)) return `new:${prefix}-${i}`;
}

const pair = (a: string, b: string) => (a < b ? `${a}|${b}` : `${b}|${a}`);

/** A suggested position only; it never implies an approved connection. */
export function nextTablePosition(draft: Draft, zoneRef: string) {
  const tables = draft.tables.filter(t => t.zoneRef === zoneRef);
  const axis = [50, 0, 100, 25, 75];
  const candidates = axis.flatMap(positionY => axis.map(positionX => ({ positionX, positionY })));
  if (!tables.length) return candidates[0];
  const clearance = (point: typeof candidates[number]) => Math.min(...tables.map(t =>
    (point.positionX - t.positionX) ** 2 + (point.positionY - t.positionY) ** 2));
  return candidates.reduce((best, point) => clearance(point) > clearance(best) ? point : best);
}

/** Client preview of the server's rules; the server remains authoritative. */
export function draftProblems(draft: Draft, cfg: FloorConfiguration): string[] {
  const problems: string[] = [];
  const current = new Map(cfg.tables.map(t => [t.id, t]));
  const zones = new Map(draft.zones.map(z => [z.ref, z]));
  const tables = new Map(draft.tables.map(t => [t.ref, t]));
  const names = new Set<string>();
  for (const z of draft.zones) {
    const name = z.name.trim();
    if (!name || Array.from(name).length > 100) problems.push('Every zone needs a name of 1–100 characters.');
    else if (names.has(name.toLowerCase())) problems.push(`Zone name "${name}" is used more than once.`);
    names.add(name.toLowerCase());
  }
  const codes = new Set<string>();
  for (const t of draft.tables) {
    const code = t.code.trim() || '(blank)';
    if (!t.code.trim() || Array.from(t.code.trim()).length > 20) problems.push('Every table needs a code of 1–20 characters.');
    else if (codes.has(code.toLowerCase())) problems.push(`Table code ${code} is used more than once (retired tables keep their codes).`);
    codes.add(code.toLowerCase());
    if (!Number.isInteger(t.capacity) || t.capacity < 1 || t.capacity > 8) problems.push(`${code}: capacity must be a whole number from 1 to 8.`);
    if (!(t.positionX >= 0 && t.positionX <= 100 && t.positionY >= 0 && t.positionY <= 100)) problems.push(`${code}: positions must be from 0 to 100.`);
    if (!zones.has(t.zoneRef)) problems.push(`${code}: choose a zone.`);

    const was = current.get(t.ref);
    if (was?.busy && (was.capacity !== t.capacity || was.code !== t.code.trim() || was.zoneId !== t.zoneRef || was.inService !== t.inService || !!was.archived !== !!t.archived || !!zones.get(t.zoneRef)?.archived)) {
      problems.push(`${was.code} is busy (${was.status.toLowerCase().replace('_', ' ')}); only its position can change now.`);
    }
    if (was?.zoneLocked && was.zoneId !== t.zoneRef) problems.push(`${was.code} has seating or connection history and cannot change zone.`);
  }
  const seen = new Set<string>();
  const old = new Map(cfg.connections.map(c => [pair(c.tableLowId, c.tableHighId), c]));
  for (const c of draft.connections) {
    const a = tables.get(c.aRef), b = tables.get(c.bRef);
    const label = `${a?.code ?? '?'} + ${b?.code ?? '?'}`;
    const key = pair(c.aRef, c.bRef);
    if (c.aRef === c.bRef) problems.push('A table cannot connect to itself.');
    if (seen.has(key)) problems.push(`Connection ${label} is listed twice.`);
    seen.add(key);
    if (!a || !b || a.zoneRef !== c.zoneRef || b.zoneRef !== c.zoneRef) problems.push(`Connection ${label} must join two tables in the same zone.`);
    else if (c.isActive && !old.get(key)?.isActive && (!zones.get(c.zoneRef)?.isActive || zones.get(c.zoneRef)?.archived || !a.inService || a.archived || !b.inService || b.archived)) {
      problems.push(`Approved connection ${label} needs two in-service tables in an active zone. Retire it first.`);
    }
    const before = old.get(key);
    if ((!before || before.isActive !== c.isActive) && (current.get(c.aRef)?.busy || current.get(c.bRef)?.busy)) {
      problems.push(`Connection ${label} touches a busy table and cannot change now.`);
    }
  }
  for (const z of draft.zones) {
    const was = cfg.zones.find(v => v.id === z.ref);
    if (was && ((!was.archived && z.archived) || (was.isActive && !z.isActive)) && cfg.tables.some(t => t.zoneId === z.ref && t.busy)) problems.push(`Zone ${was.name} has a busy table and cannot be deactivated yet.`);
  }
  if (draft.zones.length > 20 || draft.tables.length > 200 || draft.connections.length > 1000) problems.push('At most 20 zones, 200 tables and 1000 connections.');
  return [...new Set(problems)];
}

/** Total seats of an approved pair, for the explicit connection picker preview. */
export function pairPreview(draft: Draft, aRef: string, bRef: string) {
  const a = draft.tables.find(t => t.ref === aRef), b = draft.tables.find(t => t.ref === bRef);
  if (!a || !b || aRef === bRef) return null;
  return { label: `${a.code.trim()} + ${b.code.trim()}`, seats: a.capacity + b.capacity };
}

/** Readable list of what changed between two committed layouts (shown on a stale save). */
export function describeChanges(base: FloorConfiguration, latest: FloorConfiguration): string[] {
  const out: string[] = [];
  const zones = new Map(base.zones.map(z => [z.id, z]));
  for (const z of latest.zones) {
    const was = zones.get(z.id);
    if (!was) out.push(`Zone ${z.name} was added.`);
    else if (was.name !== z.name || was.isActive !== z.isActive || !!was.archived !== !!z.archived) out.push(`Zone ${was.name} changed${was.name !== z.name ? ` to ${z.name}` : ''}${was.isActive !== z.isActive ? (z.isActive ? ' (activated)' : ' (deactivated)') : ''}.`);
  }
  const tables = new Map(base.tables.map(t => [t.id, t]));
  for (const t of latest.tables) {
    const was = tables.get(t.id);
    if (!was) { out.push(`Table ${t.code} was added.`); continue; }
    const fields = (['code', 'zoneId', 'capacity', 'inService', 'archived', 'positionX', 'positionY', 'status'] as const).filter(k => was[k] !== t[k]);
    if (fields.length) out.push(`Table ${was.code}: ${fields.map(f => f === 'zoneId' ? 'zone' : f === 'status' ? `status ${was.status} → ${t.status}` : f).join(', ')} changed.`);
  }
  const edges = new Map(base.connections.map(c => [pair(c.tableLowId, c.tableHighId), c]));
  const code = (id: string) => latest.tables.find(t => t.id === id)?.code ?? id;
  for (const c of latest.connections) {
    const was = edges.get(pair(c.tableLowId, c.tableHighId));
    if (!was) out.push(`Connection ${code(c.tableLowId)} + ${code(c.tableHighId)} was approved.`);
    else if (was.isActive !== c.isActive) out.push(`Connection ${code(c.tableLowId)} + ${code(c.tableHighId)} was ${c.isActive ? 're-approved' : 'retired'}.`);
  }
  return out;
}

/**
 * Explicit stale reconciliation: three-way merge of the user's draft (edited
 * from `base`) onto `latest`. A field the user did not change takes the latest
 * value; a field both sides changed keeps the user's value and is reported as a
 * conflict to review. Rows added by others are appended so none is omitted.
 */
export function rebaseDraft(draft: Draft, base: FloorConfiguration, latest: FloorConfiguration): { draft: Draft; conflicts: string[] } {
  const conflicts: string[] = [];
  const baseDraft = draftFrom(base), latestDraft = draftFrom(latest);
  const merge = <T extends Record<string, unknown>>(label: string, mine: T, was: T | undefined, now: T | undefined, fields: (keyof T)[]): T => {
    if (!was || !now) return mine;
    const out = { ...mine };
    for (const f of fields) {
      if (mine[f] === was[f]) out[f] = now[f];
      else if (now[f] !== was[f] && now[f] !== mine[f]) conflicts.push(`${label}: ${String(f)} was changed by someone else (now ${String(now[f])}); your value ${String(mine[f])} is kept.`);
    }
    return out;
  };
  const byRef = <T extends { ref: string }>(rows: T[]) => new Map(rows.map(r => [r.ref, r]));
  const bz = byRef(baseDraft.zones), lz = byRef(latestDraft.zones);
  const zones = draft.zones.map(z => merge(`Zone ${z.name}`, z, bz.get(z.ref), lz.get(z.ref), ['name', 'isActive', 'archived']));
  for (const z of latestDraft.zones) if (!zones.some(v => v.ref === z.ref)) zones.push(z);
  const bt = byRef(baseDraft.tables), lt = byRef(latestDraft.tables);
  const tables = draft.tables.map(t => merge(`Table ${t.code}`, t, bt.get(t.ref), lt.get(t.ref), ['zoneRef', 'code', 'capacity', 'inService', 'archived', 'positionX', 'positionY']));
  for (const t of latestDraft.tables) if (!tables.some(v => v.ref === t.ref)) tables.push(t);
  const ck = (c: DraftConnection) => pair(c.aRef, c.bRef);
  const bc = new Map(baseDraft.connections.map(c => [ck(c), c])), lc = new Map(latestDraft.connections.map(c => [ck(c), c]));
  const connections = draft.connections.map(c => merge(`Connection`, c, bc.get(ck(c)), lc.get(ck(c)), ['isActive']));
  for (const c of latestDraft.connections) if (!connections.some(v => ck(v) === ck(c))) connections.push(c);
  return { draft: { baseVersion: latest.layoutVersion, zones, tables, connections }, conflicts };
}
