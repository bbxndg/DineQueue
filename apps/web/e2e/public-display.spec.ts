import { execFileSync } from 'node:child_process';
import { test, expect, type Page } from '@playwright/test';
import { withQueue, join, setReady, hostPost, sql, headers, addUser, controllableVisibility, setVisibility, countReads, AUTO, POLL_WAIT, type Fixture } from './polling-fixture';

// Sprint 3 Feat 6 / F-12 public now-serving display: P01-P03 browser checks.
// Isolated TEST_DATABASE_URL fixtures and synthetic accounts only.

const RESTAURANT = '30000000-0000-4000-8000-000000000001';

function grantAndCleanup(f: Fixture, cleanup: (() => Promise<void>)[]) {
  // Test fixture only: in real use the operator CLI is the only grant writer.
  sql(`INSERT INTO restaurant_configuration_grants(restaurant_id,user_id) VALUES ('${RESTAURANT}','${f.host.userId}');`);
  // Pushed last, so it runs first: settings reference the queue and the Host.
  cleanup.push(async () => sql(`BEGIN; DELETE FROM queue_display_audit WHERE queue_id='${f.queue}'; DELETE FROM queue_display_settings WHERE queue_id='${f.queue}'; COMMIT;`));
}

async function enableDisplay(f: Fixture, slug: string) {
  const r = await f.host.page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(f.host), data: { expectedVersion: 0, enabled: true, slug } });
  expect(r.status()).toBe(200);
}

const slugFor = (queue: string) => `disp-${queue.slice(0, 8)}`;

test('P01/P02 Host settings: default off, enable with confirmation of state, permission and CSRF denial, exact public page', async ({ browser }) => {
  await withQueue(browser, async (f, cleanup) => {
    grantAndCleanup(f, cleanup);
    const slug = slugFor(f.queue);
    const anon = await browser.newContext();
    cleanup.push(async () => { await anon.close(); });
    const publicPage = await anon.newPage();

    // Default off: the public page shows "not available" and the API is 404.
    expect((await publicPage.request.get(`/api/v1/public/displays/${slug}/now-serving`)).status()).toBe(404);
    await publicPage.goto(`/public/now-serving/${slug}`);
    await expect(publicPage.getByTestId('now-serving')).toHaveText('This display is not available.', AUTO);

    // Host with queue + configuration grant enables through the UI.
    const page = f.host.page;
    await page.goto(`/host/floor?queueId=${f.queue}`);
    await page.getByRole('link', { name: 'Public display', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Public display' })).toBeVisible();
    await expect(page.getByTestId('display-status')).toContainText('Current: Off');
    await page.getByLabel('Display address').fill('Bad Slug');
    await page.getByRole('button', { name: 'Save display settings' }).click();
    await expect(page.getByRole('alert').filter({ hasText: 'lowercase' })).toBeVisible();
    await page.getByLabel('Display address').fill(slug);
    await page.getByLabel('Show the public now-serving display').check();
    await page.getByRole('button', { name: 'Save display settings' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Saved. The public display is on.' })).toBeVisible();
    await expect(page.getByTestId('display-status')).toContainText(`Current: On · /public/now-serving/${slug} · version 1`);
    // Stale write from a second tab is 409 and leaves the saved state.
    const stale = await page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(f.host), data: { expectedVersion: 0, enabled: false, slug } });
    expect(stale.status()).toBe(409);
    expect((await stale.json()).error.code).toBe('STALE_SETTINGS');
    await page.setViewportSize({ width: 360, height: 800 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

    // Ordinary queue Host (no configuration grant): no link, page refuses, API 403.
    const ordinary = await addUser(browser, 'HOST', cleanup);
    sql(`INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES ('${ordinary.userId}','${f.queue}');`);
    cleanup.push(async () => sql(`DELETE FROM operator_queue_permissions WHERE user_id='${ordinary.userId}';`));
    await ordinary.page.goto(`/host/floor?queueId=${f.queue}`);
    await expect(ordinary.page.getByRole('link', { name: 'Public display' })).toHaveCount(0);
    await ordinary.page.goto(`/host/display?queueId=${f.queue}`);
    await expect(ordinary.page.getByRole('alert').filter({ hasText: 'no floor configuration permission' })).toBeVisible();
    expect((await ordinary.page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(ordinary), data: { expectedVersion: 1, enabled: false, slug } })).status()).toBe(403);
    expect((await f.customer.page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(f.customer), data: { expectedVersion: 1, enabled: false, slug } })).status()).toBe(403);
    // Missing CSRF token and foreign Origin.
    expect((await page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: { Origin: process.env.F01_BASE_URL! }, data: { expectedVersion: 1, enabled: false, slug } })).status()).toBe(403);
    expect((await page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: { Origin: 'https://evil.example', 'X-CSRF-Token': f.host.csrf }, data: { expectedVersion: 1, enabled: false, slug } })).status()).toBe(403);

    // Public page: anonymous, exact DTO, no private values in API or rendered source.
    const api = await publicPage.request.get(`/api/v1/public/displays/${slug}/now-serving`);
    expect(api.status()).toBe(200);
    expect(await api.json()).toEqual({ tickets: [], waiting: [] });
    expect(api.headers()['cache-control']).toContain('no-store');
    expect(api.headers()['set-cookie']).toBeUndefined();
    const source = await (await publicPage.request.get(`/public/now-serving/${slug}`)).text();
    for (const secret of [f.queue, f.host.userId, f.customer.userId, f.host.csrf, f.customer.csrf, RESTAURANT, 'Polling fixture', 'DineQueue Demo', '@example.test']) {
      expect(source).not.toContain(secret);
    }
    // No discovery through the private queue ID.
    expect((await publicPage.request.get(`/public/now-serving/${f.queue}`)).status()).toBe(404);
  });
});

async function calledCodes(page: Page) {
  return page.getByTestId('called-code').allTextContents();
}

test('P03 lifecycle propagation, visible-only single-flight polling, failure clears the current call', async ({ browser }) => {
  test.setTimeout(150_000); // several 5 s polling intervals plus a deliberately held read
  await withQueue(browser, async (f, cleanup) => {
    grantAndCleanup(f, cleanup);
    const slug = slugFor(f.queue);
    await enableDisplay(f, slug);
    const context = await browser.newContext();
    cleanup.push(async () => { await context.close(); });
    const page = await context.newPage();
    await controllableVisibility(page);
    const reads = countReads(page, '/now-serving');
    const cookieHeaders: (string | undefined)[] = [];
    page.on('request', r => { if (r.url().includes('/api/v1/public/')) cookieHeaders.push(r.headers()['cookie']); });
    await page.goto(`/public/now-serving/${slug}`);
    await expect(page.getByTestId('now-serving')).toContainText('No ticket is being called right now.', AUTO);

    const announcement = page.getByTestId('call-announcement');
    await expect(announcement).toHaveText('No ticket is being called right now.');
    await announcement.evaluate(el => {
      el.setAttribute('data-changes', '0');
      new MutationObserver(() => el.setAttribute('data-changes', String(Number(el.getAttribute('data-changes')) + 1)))
        .observe(el, { childList: true, characterData: true, subtree: true });
    });
    await expect(page.getByTestId('now-serving')).not.toHaveAttribute('aria-live', 'polite');
    // Call appears without reload; completion clears it.
    const first = await join(f.customer, f.queue);
    await expect(page.getByTestId('waiting-code')).toHaveText([first.ticketCode], AUTO);
    await expect(announcement).toHaveAttribute('data-changes', '0');
    await setReady(f.customer, first.id, true);
    await hostPost(f.host, f.queue, '/call-next');
    await expect(page.getByTestId('called-code')).toHaveText([first.ticketCode], AUTO);
    await expect(announcement).toHaveText(`Now calling ${first.ticketCode}. Please come to the host.`);
    const announced = await announcement.getAttribute('data-changes');
    await page.waitForTimeout(6000);
    await expect(announcement).toHaveAttribute('data-changes', announced!);
    await expect(page.getByTestId('waiting-code')).toHaveCount(0);
    await hostPost(f.host, f.queue, `/entries/${first.id}/complete`);
    await expect(page.getByTestId('now-serving')).toContainText('No ticket is being called right now.', AUTO);

    // A no-show also clears it.
    const second = await join(f.customer, f.queue);
    await setReady(f.customer, second.id, true);
    await hostPost(f.host, f.queue, '/call-next');
    await expect(page.getByTestId('called-code')).toHaveText([second.ticketCode], AUTO);
    sql(`UPDATE queue_entries SET status='NO_SHOW',no_show_at=called_at,no_show_by=called_by,no_show_reason='CUSTOMER_ABSENT',version=version+1 WHERE id='${second.id}';`);
    await expect(page.getByTestId('now-serving')).toContainText('No ticket is being called right now.', AUTO);
    expect(await calledCodes(page)).toEqual([]);

    // Hidden: no reads. Visible again: immediate read.
    await setVisibility(page, 'hidden');
    const hiddenAt = reads.length;
    await page.waitForTimeout(POLL_WAIT);
    expect(reads.length).toBe(hiddenAt);
    await setVisibility(page, 'visible');
    await expect.poll(() => reads.length, { timeout: 2_000 }).toBeGreaterThan(hiddenAt);

    // Single flight: while one read is held, no second read starts.
    const third = await join(f.customer, f.queue);
    await setReady(f.customer, third.id, true);
    await hostPost(f.host, f.queue, '/call-next');
    await expect(page.getByTestId('called-code')).toHaveText([third.ticketCode], AUTO);
    let release!: () => void;
    const held = new Promise<void>(resolve => { release = resolve; });
    let started = 0;
    await page.route('**/api/v1/public/displays/*/now-serving', async route => { started++; await held; await route.continue().catch(() => undefined); });
    await page.waitForTimeout(POLL_WAIT + 6_000);
    expect(started).toBe(1);
    release();
    await page.unroute('**/api/v1/public/displays/*/now-serving');

    // Failure: the current call is cleared and "unavailable" shown; recovery restores it.
    await page.route('**/api/v1/public/displays/*/now-serving', route => route.fulfill({ status: 503, body: '{}' }));
    await expect(page.getByTestId('now-serving')).toHaveText('Display unavailable. Trying again shortly.', AUTO);
    expect(await calledCodes(page)).toEqual([]);
    await page.unroute('**/api/v1/public/displays/*/now-serving');
    await expect(page.getByTestId('called-code')).toHaveText([third.ticketCode], AUTO);

    // Disabling turns the display off without a reload.
    const off = await f.host.page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(f.host), data: { expectedVersion: 1, enabled: false, slug } });
    expect(off.status()).toBe(200);
    await expect(page.getByTestId('now-serving')).toHaveText('This display is not available.', AUTO);
    expect(await calledCodes(page)).toEqual([]);
    expect(cookieHeaders.every(c => c === undefined)).toBe(true);
  });
});

test('P01 settings persist across an API restart on the same database', async ({ browser }) => {
  const script = process.env.S3_RESTART_API_SCRIPT;
  test.skip(!script, 'S3_RESTART_API_SCRIPT not set: restart cannot be exercised in this environment');
  await withQueue(browser, async (f, cleanup) => {
    grantAndCleanup(f, cleanup);
    const slug = slugFor(f.queue);
    await enableDisplay(f, slug);
    execFileSync('bash', [script!], { stdio: 'ignore' });
    await expect.poll(async () => { try { return (await f.host.page.request.get('/api/health/ready')).status(); } catch { return 0; } }, { timeout: 30_000 }).toBe(200);
    const after = await f.host.page.request.get(`/api/v1/host/queues/${f.queue}/display-settings`);
    expect(await after.json()).toEqual({ enabled: true, slug, version: 1 });
    expect((await f.host.page.request.get(`/api/v1/public/displays/${slug}/now-serving`)).status()).toBe(200);
  });
});

test('public display: reused daily numbers remain visible without displaying service dates', async ({ browser }) => {
  await withQueue(browser, async (f, cleanup) => {
    grantAndCleanup(f, cleanup);
    const slug = slugFor(f.queue);
    await enableDisplay(f, slug);
    const first = await join(f.customer, f.queue);
    await setReady(f.customer, first.id, true);
    await hostPost(f.host, f.queue, '/call-next');
    const other = await addUser(browser, 'CUSTOMER', cleanup);
    const second = await join(other, f.queue);
    sql(`UPDATE queue_entries SET service_date='2026-12-02' WHERE id='${first.id}';
      UPDATE queue_entries SET service_date='2026-12-03',sequence_number=1 WHERE id='${second.id}';`);
    const anonymous = await browser.newContext();
    cleanup.push(async () => { await anonymous.close(); });
    const page = await anonymous.newPage();
    await page.goto(`/public/now-serving/${slug}`);
    await expect(page.getByTestId('called-code')).toHaveText(first.ticketCode);
    await expect(page.getByTestId('waiting-code')).toHaveText(first.ticketCode);
    await expect(page.getByText('Service date:', { exact: false })).toHaveCount(0);
    await expect(page.getByText('Display unavailable. Trying again shortly.')).toHaveCount(0);
    // The same pair of numbers must also work when both parties are still waiting.
    sql(`UPDATE queue_entries SET status='WAITING',called_at=NULL,called_by=NULL WHERE id='${first.id}';`);
    await expect(page.getByTestId('waiting-code')).toHaveText([first.ticketCode, first.ticketCode], AUTO);
    await expect(page.getByText('Service date:', { exact: false })).toHaveCount(0);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    }
  });
});
