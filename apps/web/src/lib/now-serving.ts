// Public now-serving display reader (S3 Feat 6 / F-12). Kept free of runtime
// imports so Node's test runner can load it. Public, cookie-free, never cached.
import type { ReadOutcome } from './poll-coordinator';

export type NowServing = { tickets: { ticketCode: string; serviceDate: string; status: 'CALLED' }[]; waiting: { ticketCode: string; serviceDate: string; status: 'WAITING' }[] };

const slugShape = /^[a-z0-9][a-z0-9-]{2,63}$/;
const uuidShape = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
/** Same rule as the API: the slug format, but never a UUID (no discovery via private IDs). */
export const displaySlugPattern = { test: (slug: string) => slugShape.test(slug) && !uuidShape.test(slug) };

function invalid(): Error {
  const error = new Error('Unexpected display response');
  error.name = 'InvalidResponse';
  return error;
}

// Calendar-only validation: never convert a service date through browser timezone formatting.
function validServiceDate(value: unknown): value is string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const [year, month, day] = value.split('-').map(Number);
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return year > 0 && month >= 1 && month <= 12 && day >= 1 && day <= days[month - 1];
}

/** Exact public allowlist; no private ticket fields are accepted. */
export function parseNowServing(value: unknown): NowServing {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) throw invalid();
  const record = value as Record<string, unknown>;
  if (Object.keys(record).length !== 2 || !Array.isArray(record.tickets) || !Array.isArray(record.waiting)) throw invalid();
  const seen = new Set<string>();
  function parse<S extends 'CALLED' | 'WAITING'>(items: unknown[], status: S) {
    return items.map(item => {
      if (typeof item !== 'object' || item === null || Array.isArray(item)) throw invalid();
      const t = item as Record<string, unknown>;
      if (!validServiceDate(t.serviceDate) || Object.keys(t).length !== 3 || typeof t.ticketCode !== 'string' || !t.ticketCode.trim() || t.status !== status || seen.has(`${t.serviceDate}:${t.ticketCode}`)) throw invalid();
      seen.add(`${t.serviceDate}:${t.ticketCode}`);
      return { ticketCode: t.ticketCode, serviceDate: t.serviceDate, status };
    });
  }
  return { tickets: parse(record.tickets, 'CALLED'), waiting: parse(record.waiting, 'WAITING') };
}

/** 404 (unknown or disabled) becomes data `null` so a kiosk keeps polling and recovers when re-enabled. */
export async function readNowServing(slug: string, signal: AbortSignal, fetcher: typeof fetch = fetch): Promise<ReadOutcome<NowServing | null>> {
  const response = await fetcher(`/api/v1/public/displays/${encodeURIComponent(slug)}/now-serving`, {
    method: 'GET', credentials: 'omit', cache: 'no-store', signal, headers: { Accept: 'application/json' },
  });
  if (response.status === 404) {
    await response.body?.cancel().catch(() => undefined);
    return { kind: 'ok', data: null };
  }
  if (!response.ok) {
    await response.body?.cancel().catch(() => undefined);
    return { kind: 'status', status: response.status };
  }
  return { kind: 'ok', data: parseNowServing(await response.json()) };
}
