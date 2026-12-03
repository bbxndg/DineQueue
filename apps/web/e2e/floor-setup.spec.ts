import { test, expect, type Browser, type Page } from '@playwright/test';
import { randomUUID } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { sql, addUser, headers, setReady, type Client } from './polling-fixture';

// F-19 / S3-AC-09 browser workflows (STS F02, F06, F08 plus F01 visibility).
// Each test creates its own restaurant, queue and Hosts in the isolated TEST_DATABASE_URL.
// The configuration grant is inserted as test setup only; the product has no grant route.

type Setup = { restaurant: string; queue: string; host: Client; cleanup: (() => Promise<void>)[] };

async function withRestaurant(browser: Browser, run: (s: Setup) => Promise<void>) {
  const cleanup: (() => Promise<void>)[] = [];
  const restaurant = randomUUID(), queue = randomUUID();
  try {
    const host = await addUser(browser, 'HOST', cleanup);
    sql(`BEGIN; INSERT INTO restaurants(id,name,timezone) VALUES ('${restaurant}','Setup Bistro ${restaurant.slice(0, 4)}','Asia/Bangkok');
      INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES ('${queue}','${restaurant}','Setup walk-in','S');
      INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES ('${host.userId}','${queue}');
      INSERT INTO restaurant_configuration_grants(restaurant_id,user_id) VALUES ('${restaurant}','${host.userId}'); COMMIT;`);
    cleanup.unshift(async () => sql(`BEGIN;
      DELETE FROM operation_events WHERE queue_id='${queue}'; DELETE FROM operation_requests WHERE queue_id='${queue}';
      DELETE FROM seating_assignment_tables WHERE restaurant_id='${restaurant}'; DELETE FROM seating_assignments WHERE restaurant_id='${restaurant}';
      DELETE FROM queue_entries WHERE queue_id='${queue}'; DELETE FROM queue_day_counters WHERE queue_id='${queue}';
      DELETE FROM floor_configuration_audit WHERE restaurant_id='${restaurant}'; DELETE FROM floor_configuration_snapshots WHERE restaurant_id='${restaurant}';
      DELETE FROM table_connections WHERE restaurant_id='${restaurant}'; DELETE FROM dining_tables WHERE restaurant_id='${restaurant}';
      DELETE FROM floor_zones WHERE restaurant_id='${restaurant}'; DELETE FROM restaurant_floor_state WHERE restaurant_id='${restaurant}';
      DELETE FROM restaurant_configuration_grants WHERE restaurant_id='${restaurant}'; DELETE FROM operator_queue_permissions WHERE queue_id='${queue}';
      DELETE FROM service_queues WHERE id='${queue}'; DELETE FROM restaurants WHERE id='${restaurant}'; COMMIT;`));
    await run({ restaurant, queue, host, cleanup });
  } finally {
    for (const step of cleanup.reverse()) await step().catch(() => undefined);
  }
}

const setupUrl = (s: Setup) => `/host/floor/setup?restaurantId=${s.restaurant}`;
const table = (page: Page, code: string) => page.getByRole('listitem', { name: `Table ${code}`, exact: true });

async function addZone(page: Page, name: string) {
  await page.getByRole('button', { name: 'Add zone', exact: true }).click();
  await page.getByRole('textbox', { name: 'Zone name' }).last().fill(name);
}
async function addTable(page: Page, code: string, zone: string, seats: number, x: number) {
  await page.getByRole('button', { name: 'Add table', exact: true }).click();
  const row = page.getByRole('listitem').filter({ has: page.getByRole('textbox', { name: /^Code for / }) }).last();
  await row.getByRole('textbox', { name: /^Code for / }).fill(code);
  await table(page, code).getByRole('combobox', { name: `Zone for ${code}` }).selectOption({ label: zone });
  await table(page, code).getByRole('spinbutton', { name: `Seats for ${code}` }).fill(String(seats));
  await table(page, code).getByText('Advanced position', { exact: true }).click();
  await table(page, code).getByRole('spinbutton', { name: `Position X for ${code}` }).fill(String(x));
}

async function buildPairLayout(page: Page, s: Setup) {
  await page.goto(setupUrl(s));
  await expect(page.getByRole('heading', { name: 'Floor setup', exact: true })).toBeVisible();
  await expect(page.getByText('No connections. Tables can still be used on their own.')).toBeVisible();
  await addZone(page, 'Terrace');
  await addZone(page, 'Private');
  await addTable(page, 'T4', 'Terrace', 6, 20);
  await addTable(page, 'T5', 'Terrace', 4, 50);
  await addTable(page, 'T7', 'Private', 8, 30);
  await page.getByRole('combobox', { name: 'Connection zone' }).selectOption({ label: 'Terrace' });
  await page.getByRole('combobox', { name: 'First table' }).selectOption({ label: 'T4 (6 seats)' });
  await page.getByRole('combobox', { name: 'Second table' }).selectOption({ label: 'T5 (4 seats)' });
  await expect(page.getByText('T4 + T5 · 10 seats when combined', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Approve connection', exact: true }).click();
  await expect(page.getByRole('checkbox', { name: 'T4 + T5 approved' })).toBeChecked();
  await page.getByRole('button', { name: 'Save layout', exact: true }).click();
  await expect(page.getByRole('status').first()).toContainText('Layout saved as version 2; 5 new items created. Seating was not changed.');
}

test('F19 web setup creates the approved T4(6)+T5(4) pair, persists across an API restart and needs separate activation', async ({ browser }) => {
  await withRestaurant(browser, async s => {
    const page = s.host.page;
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/host/floor');
    await page.getByRole('link', { name: 'Floor setup', exact: true }).click();
    await expect(page).toHaveURL(/\/host\/floor\/setup/);
    await buildPairLayout(page, s);
    await expect(page.getByText('Setup walk-in: manual calling')).toBeVisible();
    await page.screenshot({ path: '/tmp/dq-s3-feat5-evidence/setup-saved-desktop.png', fullPage: true });

    const script = process.env.S3_RESTART_API_SCRIPT;
    if (script) {
      execFileSync('bash', [script], { stdio: 'ignore' });
      await expect.poll(async () => { try { return (await page.request.get('/api/health/ready')).status(); } catch { return 0; } }, { timeout: 30_000 }).toBe(200);
    }
    await page.reload();
    await expect(page.getByText('Layout version 2 · All changes saved')).toBeVisible();
    await expect(table(page, 'T4').getByRole('spinbutton', { name: 'Seats for T4' })).toHaveValue('6');
    await expect(page.getByRole('checkbox', { name: 'T4 + T5 approved' })).toBeChecked();

    // Ten people: the approved pair qualifies; lone T7 and the unconnected T4+T7 do not.
    const cfg = await (await page.request.get(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`)).json();
    const id = (code: string) => cfg.tables.find((t: { code: string }) => t.code === code).id as string;
    expect(cfg.queues[0].operationsMode).toBe('MANUAL');

    // Activation is separate and confirmed; Cancel changes nothing.
    await page.getByRole('button', { name: 'Enable seating for Setup walk-in…', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Enable seating for Setup walk-in?' });
    await expect(dialog).toContainText('cannot be switched back from the web');
    await expect(dialog).toContainText('version 2');
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(page.getByText('Setup walk-in: manual calling')).toBeVisible();
    await page.getByRole('button', { name: 'Enable seating for Setup walk-in…', exact: true }).click();
    await page.screenshot({ path: '/tmp/dq-s3-feat5-evidence/activation-confirmation.png' });
    await dialog.getByRole('button', { name: 'Enable seating', exact: true }).click();
    await expect(page.getByRole('status').first()).toHaveText('Seating is now enabled for Setup walk-in.');
    await expect(page.getByText('Setup walk-in: seating enabled')).toBeVisible();

    const customer = await addUser(browser, 'CUSTOMER', s.cleanup);
    const joined = await customer.page.request.post(`/api/v1/queues/${s.queue}/entries`, { headers: headers(customer), data: { partySize: 10 } });
    expect(joined.status()).toBe(201);
    await setReady(customer, (await joined.json()).id, true); // Lab 7: only Ready parties are matched
    const preview = async (ids: string[]) => page.request.get(`/api/v1/host/queues/${s.queue}/matching?${ids.map(v => `tableId=${v}`).join('&')}`);
    const pair = await (await preview([id('T4'), id('T5')])).json();
    expect(pair.candidates).toHaveLength(1);
    expect(pair.candidates[0].totalSeats).toBe(10);
    const lone = await (await preview([id('T7')])).json();
    expect(lone.candidates).toHaveLength(0);
    const split = await preview([id('T4'), id('T7')]);
    expect(split.status()).toBe(409);
  });
});

test('F19 stale save keeps local edits for explicit reconciliation and unsaved changes are guarded', async ({ browser }) => {
  await withRestaurant(browser, async s => {
    const page = s.host.page;
    await buildPairLayout(page, s);
    // Another session changes the layout (position of T7) after this page loaded it.
    const cfg = await (await page.request.get(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`)).json();
    const body = {
      expectedLayoutVersion: cfg.layoutVersion,
      zones: cfg.zones.map((z: { id: string; name: string; isActive: boolean }) => ({ id: z.id, name: z.name, isActive: z.isActive })),
      tables: cfg.tables.map((t: { id: string; zoneId: string; code: string; capacity: number; inService: boolean; positionX: number; positionY: number }) =>
        ({ id: t.id, zoneRef: { id: t.zoneId }, code: t.code, capacity: t.capacity, inService: t.inService, positionX: t.code === 'T7' ? 77 : t.positionX, positionY: t.positionY })),
      connections: cfg.connections.map((c: { zoneId: string; tableLowId: string; tableHighId: string; isActive: boolean }) =>
        ({ zoneRef: { id: c.zoneId }, tableARef: { id: c.tableLowId }, tableBRef: { id: c.tableHighId }, isActive: c.isActive })),
    };
    const other = await page.request.put(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`, { headers: headers(s.host), data: body });
    expect(other.status()).toBe(200);

    await table(page, 'T5').getByRole('spinbutton', { name: 'Seats for T5' }).fill('3');
    await expect(page.getByText('Unsaved changes')).toBeVisible();
    // In-app navigation asks first; dismissing keeps the page and edits.
    page.once('dialog', d => { expect(d.message()).toContain('unsaved layout changes'); void d.dismiss(); });
    await page.getByRole('link', { name: 'Restaurant floor', exact: true }).click();
    await expect(page).toHaveURL(/\/host\/floor\/setup/);
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    const stale = page.getByRole('region', { name: 'The layout changed to version 3' });
    await expect(page.getByRole('alert').filter({ hasText: 'Not saved: the layout changed' })).toBeVisible();
    await expect(stale).toContainText('Table T7: positionX changed.');
    await expect(table(page, 'T5').getByRole('spinbutton', { name: 'Seats for T5' })).toHaveValue('3');
    await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeDisabled();
    await page.screenshot({ path: '/tmp/dq-s3-feat5-evidence/stale-reconciliation.png', fullPage: true });
    await stale.getByRole('button', { name: 'Reapply my edits to version 3', exact: true }).click();
    await table(page, 'T7').getByText('Advanced position', { exact: true }).click();
    await expect(table(page, 'T7').getByRole('spinbutton', { name: 'Position X for T7' })).toHaveValue('77');
    await expect(table(page, 'T5').getByRole('spinbutton', { name: 'Seats for T5' })).toHaveValue('3');
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    await expect(page.getByRole('status').first()).toContainText('Layout saved as version 4');
    const saved = await (await page.request.get(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`)).json();
    expect(saved.tables.find((t: { code: string }) => t.code === 'T5').capacity).toBe(3);
    expect(saved.tables.find((t: { code: string }) => t.code === 'T7').positionX).toBe(77);
  });
});

test('F19 busy tables explain restrictions in the UI and the server refuses destructive edits', async ({ browser }) => {
  await withRestaurant(browser, async s => {
    const page = s.host.page;
    await buildPairLayout(page, s);
    sql(`UPDATE dining_tables SET status='OCCUPIED' WHERE restaurant_id='${s.restaurant}' AND code='T4'`);
    await page.reload();
    const t4 = table(page, 'T4');
    await t4.getByText('Advanced position', { exact: true }).click();
    await expect(t4).toContainText('Busy (occupied): only the position can change until it is released.');
    await expect(t4.getByRole('spinbutton', { name: 'Seats for T4' })).toBeDisabled();
    await expect(t4.getByRole('checkbox', { name: 'T4 in service' })).toBeDisabled();
    await expect(t4.getByRole('spinbutton', { name: 'Position X for T4' })).toBeEnabled();
    await page.getByRole('checkbox', { name: 'T4 + T5 approved' }).uncheck();
    await expect(page.getByRole('alert').filter({ hasText: 'touches a busy table' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeDisabled();
    await page.getByRole('checkbox', { name: 'T4 + T5 approved' }).check();
    await t4.getByRole('spinbutton', { name: 'Position X for T4' }).fill('44');
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    await expect(page.getByRole('status').first()).toContainText('Layout saved as version 3');
    // Hiding a control is not authorization: a direct capacity edit is refused.
    const cfg = await (await page.request.get(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`)).json();
    const body = {
      expectedLayoutVersion: cfg.layoutVersion, zones: cfg.zones.map((z: { id: string; name: string; isActive: boolean }) => ({ id: z.id, name: z.name, isActive: z.isActive })),
      tables: cfg.tables.map((t: { id: string; zoneId: string; code: string; capacity: number; inService: boolean; positionX: number; positionY: number }) =>
        ({ id: t.id, zoneRef: { id: t.zoneId }, code: t.code, capacity: t.code === 'T4' ? 5 : t.capacity, inService: t.inService, positionX: t.positionX, positionY: t.positionY })),
      connections: cfg.connections.map((c: { zoneId: string; tableLowId: string; tableHighId: string; isActive: boolean }) =>
        ({ zoneRef: { id: c.zoneId }, tableARef: { id: c.tableLowId }, tableBRef: { id: c.tableHighId }, isActive: c.isActive })),
    };
    const refused = await page.request.put(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`, { headers: headers(s.host), data: body });
    expect(refused.status()).toBe(409);
    expect((await refused.json()).error.code).toBe('TABLE_BUSY');
    sql(`UPDATE dining_tables SET status='AVAILABLE' WHERE restaurant_id='${s.restaurant}' AND code='T4'`);
  });
});

test('F19 ordinary queue Host has no setup access or self-grant action; keyboard and 360px layout work', async ({ browser }) => {
  await withRestaurant(browser, async s => {
    const cleanup: (() => Promise<void>)[] = [];
    try {
      const plain = await addUser(browser, 'HOST', cleanup);
      sql(`INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES ('${plain.userId}','${s.queue}')`);
      cleanup.unshift(async () => sql(`DELETE FROM operator_queue_permissions WHERE user_id='${plain.userId}'`));
      await plain.page.goto('/host/floor');
      await expect(plain.page.getByRole('heading', { name: 'Restaurant floor', exact: true })).toBeVisible();
      await expect(plain.page.getByRole('link', { name: 'Floor setup', exact: true })).toHaveCount(0);
      await plain.page.goto(setupUrl(s));
      await expect(plain.page.getByRole('main').getByRole('alert')).toHaveText('This restaurant is not available for floor setup on your account.');
      await expect(plain.page.getByRole('button', { name: /grant|request/i })).toHaveCount(0);
      expect((await plain.page.request.get(`/api/v1/host/restaurants/${s.restaurant}/floor-configuration`)).status()).toBe(403);
      const enable = await plain.page.request.post(`/api/v1/host/queues/${s.queue}/enable-seating`, { headers: headers(plain), data: { expectedLayoutVersion: 1, idempotencyKey: randomUUID() } });
      expect(enable.status()).toBe(403);
    } finally { for (const step of cleanup.reverse()) await step().catch(() => undefined); }

    // Keyboard-only zone creation on a narrow screen.
    const page = s.host.page;
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(setupUrl(s));
    await page.getByRole('button', { name: 'Add zone', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('textbox', { name: 'Zone name' })).toHaveCount(1);
    await page.getByRole('textbox', { name: 'Zone name' }).focus();
    await page.keyboard.type('Garden');
    await page.keyboard.press('Tab');
    await expect(page.getByRole('checkbox', { name: 'Garden active' })).toBeFocused();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: '/tmp/dq-s3-feat5-evidence/setup-mobile.png', fullPage: true });
  });
});

for (const committed of [false, true]) {
  test(`F19 uncertain save: ${committed ? 'lost response after commit' : 'stalled request'} retains draft and requires reconciliation`, async ({ browser }) => {
    await withRestaurant(browser, async s => {
      const page = s.host.page;
      await buildPairLayout(page, s);
      const originalName = await page.getByRole('textbox', { name: 'Zone name' }).first().inputValue();
      await page.getByRole('textbox', { name: 'Zone name' }).first().fill('Changed zone');
      const pattern = `**/restaurants/${s.restaurant}/floor-configuration`;
      let writes = 0;
      let release!: () => void;
      const held = new Promise<void>(resolve => { release = resolve; });
      await page.route(pattern, async route => {
        if (route.request().method() !== 'PUT') { await route.continue(); return; }
        writes++;
        if (committed) { const response = await route.fetch(); expect(response.status()).toBe(200); await route.abort(); }
        else { await held; await route.abort().catch(() => undefined); }
      });
      try {
        const save = page.getByRole('button', { name: 'Save layout', exact: true });
        await save.click();
        await expect(page.getByRole('alert').filter({ hasText: 'The save outcome could not be confirmed.' })).toBeVisible({ timeout: 15000 });
        await expect(page.getByRole('textbox', { name: 'Zone name' }).first()).toHaveValue('Changed zone');
        await expect(save).toBeDisabled();
        await expect(page.getByRole('button', { name: 'Check saved layout', exact: true })).toBeEnabled();
        await page.getByRole('button', { name: 'Check saved layout', exact: true }).click();
        const version = committed ? 3 : 2;
        const review = page.getByRole('region', { name: `The layout changed to version ${version}` });
        await expect(review).toBeVisible();
        await expect(page.getByRole('button', { name: /Reapply my edits/ })).toHaveCount(0);
        await expect(page.getByRole('textbox', { name: 'Zone name' }).first()).toHaveValue('Changed zone');
        expect(writes).toBe(1);
        await review.getByRole('button', { name: `Discard my edits and load version ${version}` }).click();
        await expect(page.getByRole('textbox', { name: 'Zone name' }).first()).toHaveValue(committed ? 'Changed zone' : originalName);
        await expect(page.getByRole('button', { name: 'Check saved layout', exact: true })).toHaveCount(0);
        await expect(page.getByText('Unsaved changes', { exact: true })).toHaveCount(0);
      } finally { release(); await page.unroute(pattern); }
    });
  });
}
