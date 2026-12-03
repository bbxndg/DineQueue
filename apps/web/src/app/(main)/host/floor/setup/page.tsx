import { HostNavigationLink as Link } from '@/components/host-navigation-link';
import { redirect } from 'next/navigation';
import { requireSession, backendGet } from '@/lib/auth';
import { configurableRestaurants } from '@/lib/host';
import { parseConfiguration, type FloorConfiguration } from '@/lib/floor-setup';
import { FloorSetupEditor } from '@/components/floor-setup-editor';
import { SignOut } from '@/components/sign-out';

// F-19: only Hosts holding an operator-provisioned restaurant configuration grant
// can open setup. There is intentionally no way to request or self-grant it here.
export default async function FloorSetupPage({ searchParams }: { searchParams: Promise<{ restaurantId?: string | string[] }> }) {
  const session = await requireSession();
  if (session.user.role !== 'HOST') redirect('/');
  const restaurants = await configurableRestaurants();
  const requested = (await searchParams).restaurantId;
  const restaurant = requested === undefined ? restaurants[0] : restaurants.find(r => r.id === requested);
  let initial: FloorConfiguration | null = null;
  let denied = !restaurant;
  if (restaurant) {
    let response: Response | null | undefined;
    try { response = await backendGet(`/api/v1/host/restaurants/${encodeURIComponent(restaurant.id)}/floor-configuration`); }
    catch { /* The editor offers Retry when only this read fails. */ }
    if (response === null || response?.status === 401) redirect('/login');
    if (response?.status === 403 || response?.status === 404) denied = true;
    else if (response?.ok) {
      try { initial = parseConfiguration(await response.json(), restaurant.id); } catch { /* Retry in the editor. */ }
    }
  }
  return <main className="mx-auto min-h-screen max-w-5xl px-4 py-8 sm:px-6">
    <header className="flex items-center justify-between gap-4 border-b border-wine/20 pb-6"><p className="text-xl font-semibold text-wine">DineQueue · Host</p><SignOut csrfToken={session.csrfToken} /></header>
    <h1 className="mt-8 text-3xl font-semibold">Floor setup</h1>
    <nav aria-label="Host navigation" className="host-nav-group mt-4 flex flex-wrap gap-4">
      <Link href="/host/queue" prefetch={false} className="action-button">Queue board</Link>
      <Link href="/host/floor" prefetch={false} className="action-button">Restaurant floor</Link>
      {restaurants.length > 1 && restaurants.map(r => <Link key={r.id} href={`/host/floor/setup?restaurantId=${encodeURIComponent(r.id)}`} prefetch={false}
        aria-current={r.id === restaurant?.id ? 'page' : undefined} className="action-button">{r.name}</Link>)}
    </nav>
    {denied ? <p role="alert" className="mt-6">{requested ? 'This restaurant is not available for floor setup on your account.' : 'Your account has no floor configuration permission. An operator grants it per restaurant; it cannot be requested here.'}</p> : <>
      <p className="mt-4 text-lg">{restaurant!.name}</p>
      <FloorSetupEditor key={restaurant!.id} restaurantId={restaurant!.id} initial={initial} csrfToken={session.csrfToken} />
    </>}
  </main>;
}
