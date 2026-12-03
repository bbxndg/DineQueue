export type OperationFilters = { from: string; to: string; zoneId: string };
export type OperationHistoryItem = { reasonCode?: string; eventKey: string; ticketCode: string; partySize: number; action: string; occurredAt: string; tableCodes: string[]; origin: 'EVENT' | 'LEGACY_TICKET' };
export type OperationHistoryPage = { items: OperationHistoryItem[]; nextCursor: string | null; timezone: string; from: string; to: string; excludesUnassigned: boolean };
export const durationNames = ['waitSeconds', 'holdToSeatSeconds', 'diningSeconds', 'cleaningSeconds', 'turnoverSeconds'] as const;
export const countNames = ['completed', 'cancelled', 'noShow', 'seatedGroups', 'closedGroups', 'waitingCount'] as const;
export type DurationMetric = { meanSeconds: number | null; sampleCount: number; excludedCount: number };
export type OperationsReport = {
  queueId: string; timezone: string; from: string; to: string; zoneId: string | null; generatedAt: string;
  counts: Record<typeof countNames[number], number>;
  metrics: Record<typeof durationNames[number], DurationMetric> & {
    noShowRate: { value: number | null; numerator: number; denominator: number };
    occupiedTableSeconds: number; utilization: number | null;
  };
  coverage: { complete: boolean; reason: string | null; inServiceTableSeconds: number | null; excludedUnassignedTickets: number };
};

const record = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;
const count = (v: unknown): v is number => Number.isSafeInteger(v) && Number(v) >= 0;
const metric = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
const nullableMetric = (v: unknown) => v === null || metric(v);
const timezone = (value: unknown): value is string => {
  if (typeof value !== 'string' || !value) return false;
  try { new Intl.DateTimeFormat('en-GB', { timeZone: value }); return true; } catch { return false; }
};
const instant = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v));
// Relative tolerance admits harmless floating-point serialization differences.
const reconciles = (actual: number, expected: number) =>
  Math.abs(actual - expected) <= 1e-9 * Math.max(1, Math.abs(actual), Math.abs(expected));
function invalid(): never { throw new Error('Unexpected operations response'); }

export function parseOperationHistory(value: unknown, filters: OperationFilters): OperationHistoryPage {
  if (!record(value) || value.from !== filters.from || value.to !== filters.to || !timezone(value.timezone)
    || !Array.isArray(value.items) || !(value.nextCursor === null || typeof value.nextCursor === 'string')
    || value.excludesUnassigned !== Boolean(filters.zoneId)) return invalid();
  const keys = new Set<string>();
  for (const row of value.items) {
    if (!record(row) || typeof row.eventKey !== 'string' || keys.has(row.eventKey) || typeof row.ticketCode !== 'string'
      || !count(row.partySize) || row.partySize < 1 || row.partySize > 16 || typeof row.action !== 'string' || (row.reasonCode !== undefined && (typeof row.reasonCode !== 'string' || row.action !== 'HOST_CANCEL' || !['CUSTOMER_LEFT', 'CUSTOMER_REQUEST', 'QUEUE_CLEANUP'].includes(String(row.reasonCode))))
      || !instant(row.occurredAt) || !['EVENT', 'LEGACY_TICKET'].includes(String(row.origin))
      || !Array.isArray(row.tableCodes) || row.tableCodes.some(code => typeof code !== 'string')) return invalid();
    keys.add(row.eventKey);
  }
  return value as unknown as OperationHistoryPage;
}

export function parseOperationsReport(value: unknown, queueId: string, filters: OperationFilters): OperationsReport {
  if (!record(value) || value.queueId !== queueId || value.from !== filters.from || value.to !== filters.to
    || value.zoneId !== (filters.zoneId || null) || !timezone(value.timezone) || !instant(value.generatedAt)
    || !record(value.counts) || !record(value.metrics) || !record(value.coverage)) return invalid();
  for (const name of countNames) if (!count(value.counts[name])) return invalid();
  for (const name of durationNames) {
    const d = value.metrics[name];
    if (!record(d) || !nullableMetric(d.meanSeconds) || !count(d.sampleCount) || !count(d.excludedCount)
      || ((d.sampleCount === 0) !== (d.meanSeconds === null))) return invalid();
  }
  const rate = value.metrics.noShowRate;
  if (!record(rate) || !count(rate.numerator) || !count(rate.denominator) || rate.numerator > rate.denominator
    || !nullableMetric(rate.value) || (typeof rate.value === 'number' && rate.value > 1)
    || ((rate.denominator === 0) !== (rate.value === null))) return invalid();
  if (!metric(value.metrics.occupiedTableSeconds) || !nullableMetric(value.metrics.utilization)
    || typeof value.coverage.complete !== 'boolean' || !(value.coverage.reason === null || typeof value.coverage.reason === 'string')
    || !nullableMetric(value.coverage.inServiceTableSeconds) || !count(value.coverage.excludedUnassignedTickets)) return invalid();
  if (rate.denominator > 0 && (typeof rate.value !== 'number'
    || !reconciles(rate.value, rate.numerator / rate.denominator))) return invalid();
  const coverage = value.coverage;
  const utilization = value.metrics.utilization;
  if (utilization !== null && (!coverage.complete || coverage.reason !== null
    || !metric(coverage.inServiceTableSeconds) || coverage.inServiceTableSeconds <= 0)) return invalid();
  if (typeof utilization === 'number' && typeof coverage.inServiceTableSeconds === 'number'
    && !reconciles(utilization, value.metrics.occupiedTableSeconds / coverage.inServiceTableSeconds)) return invalid();
  if (!coverage.complete && (utilization !== null || coverage.inServiceTableSeconds !== null)) return invalid();
  return value as unknown as OperationsReport;
}

export function appendOperationHistory(before: OperationHistoryPage, next: OperationHistoryPage): OperationHistoryPage {
  if (before.from !== next.from || before.to !== next.to || before.timezone !== next.timezone
    || before.excludesUnassigned !== next.excludesUnassigned || next.nextCursor === before.nextCursor && next.nextCursor !== null) return invalid();
  const items = [...new Map([...before.items, ...next.items].map(row => [row.eventKey, row])).values()];
  return { ...next, items };
}

export function localOperationDate(timezone: string, at = new Date()): string {
  const parts = new Intl.DateTimeFormat('en-US', { year: 'numeric', month: '2-digit', day: '2-digit', timeZone: timezone }).formatToParts(at);
  const part = (type: string) => parts.find(value => value.type === type)!.value;
  return `${part('year')}-${part('month')}-${part('day')}`;
}

export async function readOperations(view: 'history' | 'analytics', queueId: string, filters: OperationFilters, cursor: string | null, signal: AbortSignal) {
  const query = new URLSearchParams({ from: filters.from, to: filters.to });
  if (filters.zoneId) query.set('zoneId', filters.zoneId);
  if (cursor) query.set('cursor', cursor);
  const path = view === 'history' ? 'history' : 'operations-report';
  const response = await fetch(`/api/v1/host/queues/${encodeURIComponent(queueId)}/${path}?${query}`, {
    credentials: 'same-origin', cache: 'no-store', signal, headers: { Accept: 'application/json' },
  });
  if (!response.ok) { await response.body?.cancel().catch(() => undefined); return { kind: 'status' as const, status: response.status }; }
  const body: unknown = await response.json();
  return { kind: 'ok' as const, data: view === 'history' ? parseOperationHistory(body, filters) : parseOperationsReport(body, queueId, filters) };
}
