import 'server-only';
import { redirect } from 'next/navigation';
import { backendGet } from '@/lib/auth';
import { reconcileBoard } from '@/lib/live-reads';
import type { HostEntry } from '@/lib/ticket-types';
import { parseRestaurants, type ConfigurableRestaurant } from '@/lib/floor-setup';

export type { HostEntry };
export type HostQueue = { operationsMode: 'MANUAL' | 'SEATING'; id: string; name: string; restaurantName: string; timezone: string; isActive: boolean };

async function hostGet<T>(path: string): Promise<T> {
  const response = await backendGet(path);
  if (!response || response.status === 401) redirect('/login');
  if (response.status === 403) redirect('/');
  if (!response.ok) throw new Error('Queue service is temporarily unavailable.');
  return response.json();
}

/** Restaurants this Host may configure (F-19). A queue grant alone yields an empty list. */
export async function configurableRestaurants(): Promise<ConfigurableRestaurant[]> {
  return parseRestaurants(await hostGet<unknown>('/api/v1/host/restaurants'));
}

/** For navigation only: a failed lookup hides the link instead of breaking the page. */
export async function canConfigureFloor(): Promise<boolean> {
  try {
    const response = await backendGet('/api/v1/host/restaurants');
    return !!response?.ok && parseRestaurants(await response.json()).length > 0;
  } catch { return false; }
}

export async function assignedQueues(): Promise<HostQueue[]> {
  return (await hostGet<{ queues: HostQueue[] }>('/api/v1/host/queues')).queues;
}

// queueId must come from assignedQueues(), never directly from the URL.
export async function queueBoard(queueId: string) {
  const id = encodeURIComponent(queueId);
  const [waiting, current] = await Promise.all([
    hostGet<{ entries: HostEntry[] }>(`/api/v1/host/queues/${id}/entries?status=WAITING`),
    hostGet<{ entry: HostEntry | null }>(`/api/v1/host/queues/${id}/current`),
  ]);
  // Same duplicate-ID reconciliation as the polled client view (CALLED wins).
  return reconcileBoard(waiting.entries, current.entry);
}
