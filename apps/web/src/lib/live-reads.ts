// Client-side read-only fetchers for polling. Same-origin, cookie-authenticated,
// never cached. Server-only helpers (lib/tickets, lib/host) must not be imported
// into client components; this module carries no secrets or upstream URLs.
import type { ReadOutcome } from '@/lib/poll-coordinator';
import type { HostEntry, Ticket } from '@/lib/ticket-types';

class InvalidResponse extends Error {
  constructor() { super('Unexpected response shape'); this.name = 'InvalidResponse'; }
}

async function getJSON(path: string, signal: AbortSignal): Promise<ReadOutcome<unknown>> {
  const response = await fetch(path, {
    method: 'GET', credentials: 'same-origin', cache: 'no-store', signal,
    headers: { Accept: 'application/json' },
  });
  if (!response.ok) {
    // Drain without trusting the body; status alone drives handling.
    await response.body?.cancel().catch(() => undefined);
    return { kind: 'status', status: response.status };
  }
  return { kind: 'ok', data: await response.json() };
}

const isObject = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null;
// A malformed body is a failure, never an empty list.
function entity<T>(value: unknown): T {
  if (!isObject(value) || typeof value.id !== 'string' || typeof value.status !== 'string' || typeof value.isReady !== 'boolean') {
    throw new InvalidResponse();
  }
  return value as T;
}
function entityList<T>(value: unknown): T[] {
  if (!isObject(value) || !Array.isArray(value.entries)) throw new InvalidResponse();
  return value.entries.map(item => entity<T>(item));
}

// Owned status fields are required by the F-17 contract. Reject an inconsistent
// response so the refresh coordinator retains its last successful snapshot.
export function parseTicket(value: unknown): Ticket {
  const ticket = entity<Ticket>(value);
  const statuses = ['WAITING', 'CALLED', 'COMPLETED', 'CANCELLED', 'NO_SHOW'];
  if (!statuses.includes(ticket.status)
    || typeof ticket.observedAt !== 'string'
    || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(ticket.observedAt)
    || !Number.isFinite(Date.parse(ticket.observedAt))) throw new InvalidResponse();
  const estimate = ticket.estimate;
  if (!isObject(estimate) || estimate.available !== false || estimate.minutes !== null
    || estimate.reason !== 'INSUFFICIENT_DATA') throw new InvalidResponse();
  switch (ticket.positionReason) {
    case 'READY_ORDER':
      if (ticket.status !== 'WAITING' || !ticket.isReady || !Number.isSafeInteger(ticket.position)
        || ticket.position === null || ticket.position < 1) throw new InvalidResponse();
      break;
    case 'NOT_READY':
      if (ticket.status !== 'WAITING' || ticket.isReady || ticket.position !== null) throw new InvalidResponse();
      break;
    case 'TABLE_DEPENDENT':
      if (ticket.status !== 'WAITING' || ticket.position !== null) throw new InvalidResponse();
      break;
    case 'NOT_WAITING':
      if (ticket.status === 'WAITING' || ticket.position !== null) throw new InvalidResponse();
      break;
    default: throw new InvalidResponse();
  }
  return ticket;
}

export function parseActiveTickets(value: unknown): Ticket[] {
  if (!isObject(value) || !Array.isArray(value.entries)) throw new InvalidResponse();
  return value.entries.map(parseTicket);
}

export async function readActiveTickets(signal: AbortSignal): Promise<ReadOutcome<Ticket[]>> {
  const result = await getJSON('/api/v1/me/queue-entries/active', signal);
  return result.kind === 'ok' ? { kind: 'ok', data: parseActiveTickets(result.data) } : result;
}

export async function readTicket(id: string, signal: AbortSignal): Promise<ReadOutcome<Ticket>> {
  const result = await getJSON(`/api/v1/me/queue-entries/${encodeURIComponent(id)}`, signal);
  return result.kind === 'ok' ? { kind: 'ok', data: parseTicket(result.data) } : result;
}

export type HostBoardState = { current: HostEntry | null; waiting: HostEntry[] };

// Waiting and current are two independent reads, not an atomic snapshot. A
// ticket seen in both (called between the reads) is shown only as CALLED.
export function reconcileBoard(waiting: HostEntry[], current: HostEntry | null): HostBoardState {
  if (!current) return { current, waiting };
  return { current, waiting: waiting.filter(entry => entry.id !== current.id) };
}

export async function readHostBoard(queueId: string, signal: AbortSignal): Promise<ReadOutcome<HostBoardState>> {
  const base = `/api/v1/host/queues/${encodeURIComponent(queueId)}`;
  const [waiting, current] = await Promise.all([
    getJSON(`${base}/entries?status=WAITING`, signal),
    getJSON(`${base}/current`, signal),
  ]);
  // Report the most serious access status first so protected state is cleared.
  for (const status of [401, 403, 404]) {
    if ((waiting.kind === 'status' && waiting.status === status) || (current.kind === 'status' && current.status === status)) {
      return { kind: 'status', status };
    }
  }
  if (waiting.kind === 'status') return waiting;
  if (current.kind === 'status') return current;
  if (!isObject(current.data) || !('entry' in current.data)) throw new InvalidResponse();
  const entry = current.data.entry === null ? null : entity<HostEntry>(current.data.entry);
  return { kind: 'ok', data: reconcileBoard(entityList<HostEntry>(waiting.data), entry) };
}
