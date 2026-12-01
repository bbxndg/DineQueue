import { test, expect, type Browser, type Page } from '@playwright/test';
import { randomUUID } from 'node:crypto';
import { addUser, headers, sql, type Client } from './polling-fixture';

type Fixture = { host: Client; queue: string; root: string; url: string };

// Each regression owns its restaurant, grants and queue; it never edits the
// shared demo floor or relies on the ordering of generated table UUIDs.
async function withRestaurant(browser: Browser, run: (f: Fixture) => Promise<void>) {
  const cleanup: (() => Promise<void>)[] = [];
  const restaurant = randomUUID(), queue = randomUUID();
  try {
    const host = await addUser(browser, 'HOST', cleanup);
    sql(`BEGIN;
      INSERT INTO restaurants(id,name,timezone) VALUES ('${restaurant}','Compatibility fixture','Asia/Bangkok');
      INSERT INTO service_queues(id,restaurant_id,name,ticket_prefix) VALUES ('${queue}','${restaurant}','Compatibility queue','K');
      INSERT INTO operator_queue_permissions(user_id,queue_id) VALUES ('${host.userId}','${queue}');
      INSERT INTO restaurant_configuration_grants(restaurant_id,user_id) VALUES ('${restaurant}','${host.userId}'); COMMIT;`);
    // Last registered runs first: remove FK references before addUser deletes its user.
    cleanup.push(async () => sql(`BEGIN;
      DELETE FROM queue_display_audit WHERE queue_id='${queue}';
      DELETE FROM queue_display_settings WHERE queue_id='${queue}';
      DELETE FROM floor_configuration_audit WHERE restaurant_id='${restaurant}';
      DELETE FROM floor_configuration_snapshots WHERE restaurant_id='${restaurant}';
      DELETE FROM table_connections WHERE restaurant_id='${restaurant}';
      DELETE FROM dining_tables WHERE restaurant_id='${restaurant}';
      DELETE FROM floor_zones WHERE restaurant_id='${restaurant}';
      DELETE FROM restaurant_floor_state WHERE restaurant_id='${restaurant}';
      DELETE FROM restaurant_configuration_grants WHERE restaurant_id='${restaurant}';
      DELETE FROM operator_queue_permissions WHERE queue_id='${queue}';
      DELETE FROM service_queues WHERE id='${queue}';
      DELETE FROM restaurants WHERE id='${restaurant}'; COMMIT;`));
    await run({ host, queue, root: `/api/v1/host/restaurants/${restaurant}/floor-configuration`, url: `/host/floor/setup?restaurantId=${restaurant}` });
  } finally {
    for (const step of cleanup.reverse()) await step();
  }
}

async function configure(f: Fixture, zoneName: string, code: string) {
  const initial = await f.host.page.request.get(f.root);
  expect(initial.status()).toBe(200);
  const response = await f.host.page.request.put(f.root, { headers: headers(f.host), data: {
    expectedLayoutVersion: (await initial.json()).layoutVersion,
    zones: [{ key: 'zone', name: zoneName, isActive: true }],
    tables: [{ key: 'table', zoneRef: { key: 'zone' }, code, capacity: 4, inService: true, positionX: 50, positionY: 50 }],
    connections: [],
  } });
  expect(response.status()).toBe(200);
}

async function noOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(await page.evaluate(() => innerWidth + 1));
}

test('local compatibility: maximum Unicode labels can be typed, saved and reloaded', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page, zone = '😀'.repeat(100), code = '😀'.repeat(20);
    await page.goto(f.url);
    await page.getByRole('button', { name: 'Add zone', exact: true }).click();
    const zoneInput = page.getByRole('textbox', { name: 'Zone name', exact: true });
    await zoneInput.fill(zone);
    await expect(zoneInput).toHaveValue(zone); // native UTF-16 maxLength must not truncate
    await page.getByRole('button', { name: 'Add table', exact: true }).click();
    await page.getByRole('textbox', { name: /^Code for / }).fill(code);
    await expect(page.getByRole('textbox', { name: `Code for ${code}`, exact: true })).toHaveValue(code);
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    await expect(page.getByText('Layout version 2 · All changes saved')).toBeVisible();
    await page.reload();
    await expect(page.getByRole('textbox', { name: 'Zone name', exact: true })).toHaveValue(zone);
    await expect(page.getByRole('textbox', { name: `Code for ${code}`, exact: true })).toHaveValue(code);
    await page.getByRole('textbox', { name: 'Zone name', exact: true }).fill(zone + '😀');
    await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeDisabled();
    await expect(page.getByRole('alert').filter({ hasText: 'Every zone needs a name of 1–100 characters.' })).toBeVisible();
    await page.getByRole('textbox', { name: 'Zone name', exact: true }).fill(zone);
    await page.getByRole('textbox', { name: `Code for ${code}`, exact: true }).fill(code + '😀');
    await expect(page.getByRole('alert').filter({ hasText: 'Every table needs a code of 1–20 characters.' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeDisabled();
  });
});

test('local compatibility: API-created Unicode labels allow position-only edits', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page, zone = '😀'.repeat(51), code = '😀'.repeat(11);
    await configure(f, zone, code);
    await page.goto(f.url);
    await page.getByRole('spinbutton', { name: `Position X for ${code}`, exact: true }).fill('60');
    await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeEnabled();
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    await expect(page.getByText('Layout version 3 · All changes saved')).toBeVisible();
    const saved = await (await page.request.get(f.root)).json();
    expect(saved.zones[0].name).toBe(zone);
    expect(saved.tables[0]).toMatchObject({ code, positionX: 60 });
  });
});

test('local compatibility: long floor labels fit map and list at 360px and 1280px', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page, zone = 'B'.repeat(100), code = 'W'.repeat(20);
    await configure(f, zone, code);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/host/floor?queueId=${f.queue}`);
      await expect(page.getByRole('heading', { name: zone, exact: true })).toBeVisible();
      await noOverflow(page);
      const select = page.getByRole('combobox', { name: 'Zone', exact: true });
      const bounds = await select.boundingBox();
      expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
      await expect(page.getByRole('button', { name: `${code}, 4 seats, available`, exact: true })).toBeEnabled();
      await page.getByRole('button', { name: 'list view', exact: true }).click();
      await noOverflow(page);
      await expect(page.getByRole('button', { name: `Select ${code}`, exact: true })).toBeVisible();
      await page.screenshot({ path: `/tmp/dq-ui-fix-evidence/floor-long-labels-${width}.png`, fullPage: true });
    }
  });
});

test('local compatibility: maximum display slug fits at 360px and 1280px', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page, slug = 's'.repeat(56) + f.queue.slice(0, 8);
    await page.goto(`/host/display?queueId=${f.queue}`);
    await page.setViewportSize({ width: 360, height: 900 });
    await page.getByLabel('Display address').fill(slug);
    await page.getByLabel('Show the public now-serving display').check();
    await page.getByRole('button', { name: 'Save display settings', exact: true }).click();
    await expect(page.getByTestId('display-status')).toContainText(`Current: On · /public/now-serving/${slug}`);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      await page.reload();
      await expect(page.getByTestId('display-status')).toContainText(slug);
      await noOverflow(page);
      await page.screenshot({ path: `/tmp/dq-ui-fix-evidence/display-long-slug-${width}.png`, fullPage: true });
    }
  });
});
