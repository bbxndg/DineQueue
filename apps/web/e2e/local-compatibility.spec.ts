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
    await page.getByRole('listitem', { name: `Table ${code}`, exact: true }).getByText('Advanced position', { exact: true }).click();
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

// Compare browser-rendered geometry: SVG coordinates and table cards must use
// the same inset, including after a viewport resize.
test('floor map: boundary connections stay centered on cards at mobile and desktop widths', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page;
    const cfg = await (await page.request.get(f.root)).json();
    expect((await page.request.put(f.root, { headers: headers(f.host), data: {
      expectedLayoutVersion: cfg.layoutVersion,
      zones: [{ key: 'zone', name: 'Boundary', isActive: true }],
      tables: [
        { key: 'a', zoneRef: { key: 'zone' }, code: 'LEFT', capacity: 4, inService: true, positionX: 0, positionY: 0 },
        { key: 'b', zoneRef: { key: 'zone' }, code: 'RIGHT', capacity: 4, inService: true, positionX: 100, positionY: 100 },
      ],
      connections: [{ zoneRef: { key: 'zone' }, tableARef: { key: 'a' }, tableBRef: { key: 'b' }, isActive: true }],
    } })).status()).toBe(200);
    await page.goto(`/host/floor?queueId=${f.queue}`);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      const map = page.getByLabel('Boundary table map', { exact: true });
      await map.scrollIntoViewIfNeeded();
      await expect.poll(() => map.evaluate(el => {
        const line = el.querySelector('line');
        const matrix = line?.ownerSVGElement?.getScreenCTM();
        // The responsive map measures its container after hydration. Keep
        // polling until the measured line exists instead of racing that frame.
        if (!line || !matrix) return Number.POSITIVE_INFINITY;
        const centers = [...el.querySelectorAll('button')].map(button => {
          const rect = button.getBoundingClientRect();
          return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
        });
        return Math.max(...[1, 2].map(i => {
          const point = new DOMPoint(Number(line.getAttribute(`x${i}`)), Number(line.getAttribute(`y${i}`))).matrixTransform(matrix);
          return Math.min(...centers.map(center => Math.hypot(point.x - center.x, point.y - center.y)));
        }));
      })).toBeLessThanOrEqual(2);
      await noOverflow(page);
      await page.screenshot({ path: `/tmp/dq-map-fix-evidence/boundary-${width}.png`, fullPage: true });
    }
  });
});

test('floor map: tables added through setup are separately clickable without editing positions', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page;
    await page.goto(f.url);
    await page.getByRole('button', { name: 'Add zone', exact: true }).click();
    await page.getByRole('textbox', { name: 'Zone name', exact: true }).fill('New tables');
    await page.getByRole('button', { name: 'Add table', exact: true }).click();
    await page.getByRole('button', { name: 'Add table', exact: true }).click();
    await page.getByRole('button', { name: 'Save layout', exact: true }).click();
    await expect(page.getByText('Layout version 2 · All changes saved')).toBeVisible();
    await page.goto(`/host/floor?queueId=${f.queue}`);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      for (const code of ['T1', 'T2']) {
        const button = page.getByRole('button', { name: `${code}, 2 seats, available`, exact: true });
        await button.click({ timeout: 3000 });
        await expect(button).toHaveAttribute('aria-pressed', 'true');
        await button.click();
      }
      await noOverflow(page);
      await page.screenshot({ path: `/tmp/dq-map-fix-evidence/new-tables-${width}.png`, fullPage: true });
    }
  });
});

test('floor map: existing overlapping positions offer a working list fallback', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page;
    await configure(f, 'Overlap', 'FIRST');
    const cfg = await (await page.request.get(f.root)).json(), table = cfg.tables[0], zone = cfg.zones[0];
    expect((await page.request.put(f.root, { headers: headers(f.host), data: {
      expectedLayoutVersion: cfg.layoutVersion,
      zones: [{ id: zone.id, name: zone.name, isActive: true }],
      tables: [
        { id: table.id, zoneRef: { id: zone.id }, code: 'FIRST', capacity: 4, inService: true, positionX: 50, positionY: 50 },
        { key: 'second', zoneRef: { id: zone.id }, code: 'SECOND', capacity: 4, inService: true, positionX: 50, positionY: 50 },
      ], connections: [],
    } })).status()).toBe(200);
    await page.goto(`/host/floor?queueId=${f.queue}`);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      await page.getByRole('button', { name: 'map view', exact: true }).click();
      const map = page.getByLabel('Overlap table map', { exact: true });
      await map.scrollIntoViewIfNeeded();
      await expect(page.getByText('Some tables overlap in Map view.', { exact: false })).toBeVisible();
      await page.screenshot({ path: `/tmp/dq-map-fix-evidence/overlap-${width}.png`, fullPage: true });
      await page.getByRole('button', { name: 'Use List view', exact: true }).click();
      await page.getByRole('button', { name: 'Select FIRST', exact: true }).click();
      await expect(page.getByRole('button', { name: 'Deselect FIRST', exact: true })).toHaveAttribute('aria-pressed', 'true');
      await page.getByRole('button', { name: 'Deselect FIRST', exact: true }).click();
      await noOverflow(page);
    }
    const saved = await (await page.request.get(f.root)).json();
    expect(saved.tables.map((t: { positionX: number; positionY: number }) => [t.positionX, t.positionY])).toEqual([[50, 50], [50, 50]]);
  });
});

test('floor setup: pointer and keyboard movement stay in draft until Save; cancel, bounds and reload work', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    await configure(f, 'Drag zone', 'DRAG');
    const page = f.host.page;
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(f.url);
    const map = page.getByLabel('Editable floor map', { exact: true });
    const table = page.getByRole('button', { name: 'Move table DRAG', exact: true });
    const puts: string[] = [];
    page.on('request', r => { if (r.method() === 'PUT') puts.push(r.url()); });
    await table.scrollIntoViewIfNeeded();
    const initial = (await table.boundingBox())!;
    const cx = initial.x + initial.width / 2, cy = initial.y + initial.height / 2;
    await page.mouse.move(cx, cy); await page.mouse.down(); await page.mouse.move(cx + 90, cy + 50, { steps: 8 }); await page.mouse.up();
    await expect(page.getByText('Unsaved changes', { exact: true })).toBeVisible();
    expect((await table.boundingBox())!.x).toBeGreaterThan(initial.x + 30);
    expect(puts).toEqual([]);
    const unsaved = await (await page.request.get(f.root)).json();
    expect(unsaved.tables[0]).toMatchObject({ positionX: 50, positionY: 50 });
    expect(unsaved.connections).toEqual([]);
    // A cancelled drag restores the draft location, not the saved location.
    const beforeCancel = (await table.boundingBox())!;
    await page.mouse.move(beforeCancel.x + 40, beforeCancel.y + 40); await page.mouse.down();
    await page.mouse.move(beforeCancel.x - 40, beforeCancel.y - 20, { steps: 5 });
    await table.press('Escape'); await page.mouse.up();
    expect(Math.abs((await table.boundingBox())!.x - beforeCancel.x)).toBeLessThan(2);
    await table.focus(); await table.press('Shift+ArrowRight');
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByText('Layout version 3 · All changes saved')).toBeVisible();
    expect(puts).toHaveLength(1);
    const saved = await (await page.request.get(f.root)).json();
    expect(saved.tables[0].positionX).toBeGreaterThan(50);
    expect(saved.tables[0].positionX).toBeLessThanOrEqual(100);
    expect(saved.connections).toEqual([]);
    await page.reload();
    await table.scrollIntoViewIfNeeded();
    await expect(page.getByText('Layout version 3 · All changes saved')).toBeVisible();
    await table.click(); await page.getByRole('button', { name: 'Edit table details', exact: true }).click();
    await expect(page.getByRole('textbox', { name: 'Code for DRAG', exact: true })).toBeFocused();
    const row = page.getByRole('listitem', { name: 'Table DRAG', exact: true });
    await row.getByText('Advanced position', { exact: true }).click();
    await expect(page.getByRole('spinbutton', { name: 'Position X for DRAG', exact: true })).toHaveValue(String(saved.tables[0].positionX));
    // Keyboard bounds and a mobile viewport use the same draft values.
    await page.setViewportSize({ width: 360, height: 900 });
    await table.focus(); for (let i = 0; i < 12; i++) await table.press('Shift+ArrowRight');
    await expect(page.getByRole('spinbutton', { name: 'Position X for DRAG', exact: true })).toHaveValue('100');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(361);
    await table.scrollIntoViewIfNeeded();
    const touchBox = (await table.boundingBox())!;
    const touch = await page.context().newCDPSession(page);
    await touch.send('Emulation.setTouchEmulationEnabled', { enabled: true });
    const touchX = touchBox.x + touchBox.width / 2, touchY = touchBox.y + touchBox.height / 2;
    await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: touchX, y: touchY }] });
    await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: touchX - 40, y: touchY }] });
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    expect(Number(await page.getByRole('spinbutton', { name: 'Position X for DRAG', exact: true }).inputValue())).toBeLessThan(100);
    await touch.detach();
    await map.scrollIntoViewIfNeeded();
    await page.screenshot({ path: '/tmp/dq-drag-mobile.png', fullPage: true });
  });
});


test('floor setup: Add table here targets the selected layout zone and saves through the toolbar', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page;
    const cfg = await (await page.request.get(f.root)).json();
    expect((await page.request.put(f.root, { headers: headers(f.host), data: {
      expectedLayoutVersion: cfg.layoutVersion,
      zones: [{ key: 'one', name: 'Main', isActive: true }, { key: 'two', name: 'Second', isActive: true }],
      tables: [], connections: [],
    } })).status()).toBe(200);
    await page.goto(f.url);
    await page.getByRole('combobox', { name: 'Layout zone', exact: true }).selectOption({ label: 'Second' });
    await page.getByRole('button', { name: 'Add table here', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Move table T1', exact: true })).toBeVisible();
    await page.getByRole('combobox', { name: 'Seats for selected table', exact: true }).selectOption('6');
    await expect(page.getByRole('button', { name: 'Move table T1', exact: true })).toContainText('6 seats');
    await page.getByRole('button', { name: 'Save changes', exact: true }).click();
    await expect(page.getByText('Layout version 3 · All changes saved')).toBeVisible();
    const saved = await (await page.request.get(f.root)).json();
    expect(saved.tables).toHaveLength(1);
    expect(saved.tables[0].capacity).toBe(6);
    expect(saved.tables[0].zoneId).toBe(saved.zones.find((z: { name: string }) => z.name === 'Second').id);
  });
});

test('floor setup: pause and Archive/Restore survive saving without losing approved connections', async ({ browser }) => {
  await withRestaurant(browser, async f => {
    const page = f.host.page;
    const initial = await (await page.request.get(f.root)).json();
    expect((await page.request.put(f.root, { headers: headers(f.host), data: {
      expectedLayoutVersion: initial.layoutVersion,
      zones: [{ key: 'main', name: 'Main', isActive: true }, { key: 'other', name: 'Other', isActive: true }],
      tables: ['one', 'two'].map((key, i) => ({ key, zoneRef: { key: 'main' }, code: `T${i + 1}`, capacity: 2, inService: true, positionX: 20 + i * 50, positionY: 50 })),
      connections: [{ zoneRef: { key: 'main' }, tableARef: { key: 'one' }, tableBRef: { key: 'two' }, isActive: true }],
    } })).status()).toBe(200);
    page.on('dialog', d => d.accept());
    const load = async () => { await page.goto(f.url); await page.getByRole('combobox', { name: 'Layout zone', exact: true }).selectOption({ label: 'Main' }); };
    const save = async () => {
      const response = page.waitForResponse(r => r.url().endsWith(f.root) && r.request().method() === 'PUT');
      await page.getByRole('button', { name: 'Save changes', exact: true }).click();
      expect((await response).status()).toBe(200);
      await expect(page.getByText(/All changes saved/)).toBeVisible();
    };
    await load();
    await page.getByRole('checkbox', { name: 'Main active', exact: true }).uncheck(); await save(); await load();
    await expect(page.getByRole('checkbox', { name: 'Main active', exact: true })).not.toBeChecked();
    await page.getByRole('checkbox', { name: 'Main active', exact: true }).check(); await save(); await load();
    await expect(page.getByLabel('Editable floor map', { exact: true }).locator('line')).toHaveCount(1);
    const row = page.getByRole('listitem', { name: 'Table T1', exact: true });
    await row.getByRole('button', { name: 'Archive table', exact: true }).click(); await save(); await load();
    await expect(row).toHaveCount(0);
    await page.getByRole('checkbox', { name: 'Show archived', exact: true }).check();
    await row.getByRole('button', { name: 'Restore table', exact: true }).click(); await save(); await load();
    await expect(page.getByLabel('Editable floor map', { exact: true }).locator('line')).toHaveCount(1);
    const zone = page.locator('li').filter({ has: page.getByRole('checkbox', { name: 'Main active', exact: true }) });
    await zone.getByRole('button', { name: 'Archive zone', exact: true }).click(); await save(); await page.goto(f.url);
    await expect(page.getByRole('checkbox', { name: 'Main active', exact: true })).toHaveCount(0);
    await page.getByRole('checkbox', { name: 'Show archived', exact: true }).check();
    await page.locator('li').filter({ has: page.getByRole('checkbox', { name: 'Main active', exact: true }) }).getByRole('button', { name: 'Restore zone' }).click();
    await save(); await load();
    await expect(page.getByLabel('Editable floor map', { exact: true }).locator('line')).toHaveCount(1);
  });
});
