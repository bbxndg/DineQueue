import { test, expect } from '@playwright/test';
import { withQueue, join, setReady, hostPost, sql, addQueue } from './polling-fixture';

// R07 uses generated accounts/queue in an isolated database; no public data.
test('S3 operations: real manual outcome, filters, empty history, stale recovery and revoked grant', async ({ browser }) => {
  await withQueue(browser, async f => {
    const ticket = await join(f.customer, f.queue);
    await setReady(f.customer, ticket.id, true);
    await hostPost(f.host, f.queue, '/call-next');
    await hostPost(f.host, f.queue, `/entries/${ticket.id}/complete`);
    const page = f.host.page;
    await page.goto(`/host/history?queueId=${f.queue}`);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByRole('heading', { name: `${ticket.ticketCode} · COMPLETED` })).toBeVisible();
    await expect(page.getByText('Legacy ticket. Time shown is when it joined.')).toBeVisible();
    await page.screenshot({ path: '/tmp/dq-s3-feat4-evidence/history-desktop.png', fullPage: true });
    const endpoint = `**/api/v1/host/queues/${f.queue}/history?*`;
    await page.route(endpoint, route => route.fulfill({ status: 503, body: '{}' }));
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.locator('section').getByRole('alert')).toContainText('Showing the last successful result.');
    await expect(page.getByRole('heading', { name: `${ticket.ticketCode} · COMPLETED` })).toBeVisible();
    await page.unroute(endpoint);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.locator('section').getByRole('alert')).toHaveCount(0);
    await page.getByLabel('From', { exact: true }).fill('2020-01-01');
    await page.getByLabel('To', { exact: true }).fill('2020-01-01');
    await expect(page.getByLabel('Operations results')).toHaveCount(0);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('No history records for this period.')).toBeVisible();
    await page.getByRole('link', { name: 'Analytics', exact: true }).click();
    // Review #72: History and Analytics both have an "Apply filters" button. Wait until the
    // client navigation has rendered Analytics, or the click can hit the outgoing History form.
    await expect(page).toHaveURL(/\/host\/analytics\?/);
    await expect(page.getByRole('heading', { name: 'Operations analytics', level: 1 })).toBeVisible();
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('Completed means the waitlist interaction finished. Dining checkout is counted separately.')).toBeVisible();
    await expect(page.getByText('Completed waitlist tickets').locator('..')).toContainText('1');
    await expect(page.getByRole('table')).toContainText('Samples');
    await expect(page.getByText('Configuration history does not cover this whole interval.')).toBeVisible();
    await page.setViewportSize({ width: 360, height: 800 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: '/tmp/dq-s3-feat4-evidence/analytics-mobile.png', fullPage: true });
    const reportEndpoint = `**/api/v1/host/queues/${f.queue}/operations-report?*`;
    await page.route(reportEndpoint, route => route.fulfill({ status: 200, contentType: 'application/json', body: '{"metrics":null}' }));
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.locator('section').getByRole('alert')).toContainText('Showing the last successful result.');
    await page.unroute(reportEndpoint);
    // Individually valid fields with inconsistent ratios must also keep stale data.
    for (const kind of ['rate', 'utilization']) {
      await page.route(reportEndpoint, async route => {
        const response = await route.fetch();
        const body = await response.json();
        if (kind === 'rate') body.metrics.noShowRate = { numerator: 1, denominator: 2, value: 0.9 };
        else {
          body.metrics.occupiedTableSeconds = 1200; body.metrics.utilization = 0.9;
          body.coverage = { ...body.coverage, complete: true, reason: null, inServiceTableSeconds: 2400 };
        }
        await route.fulfill({ response, json: body });
      });
      await page.getByRole('button', { name: 'Apply filters' }).click();
      await expect(page.locator('section').getByRole('alert')).toContainText('Showing the last successful result.');
      await expect(page.getByText('Completed waitlist tickets').locator('..')).toContainText('1');
      await page.unroute(reportEndpoint);
    }
    sql(`DELETE FROM operator_queue_permissions WHERE queue_id='${f.queue}' AND user_id='${f.host.userId}'`);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.locator('section').getByRole('alert')).toContainText('no longer available');
    await expect(page.getByLabel('Operations results')).toHaveCount(0);
  });
});

test('S3 operations history: Load more uses stable event keys and filter changes reset pagination', async ({ browser }) => {
  await withQueue(browser, async (f, cleanup) => {
    // Distinct legacy outcomes with equal timestamps exercise real keyset paging.
    sql(`INSERT INTO queue_entries(id,queue_id,customer_id,service_date,sequence_number,party_size,status,joined_at,called_at,called_by,completed_at,completed_by)
      SELECT gen_random_uuid(),'${f.queue}','${f.customer.userId}',(now() AT TIME ZONE 'Asia/Bangkok')::date,n,3,'COMPLETED',now()-interval '2 minutes',now()-interval '1 minute','${f.host.userId}',now(),'${f.host.userId}' FROM generate_series(1,45) n`);
    const page = f.host.page;
    await page.goto(`/host/history?queueId=${f.queue}`);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByLabel('Operations results').getByRole('listitem')).toHaveCount(20);
    const loadMore = page.getByRole('button', { name: 'Load more' });
    const status = page.getByRole('status').filter({ hasText: 'history records loaded' });
    await expect(status).toHaveText('20 history records loaded.');
    await expect(status).toHaveAttribute('aria-live', 'polite');
    await loadMore.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByLabel('Operations results').getByRole('listitem')).toHaveCount(40);
    await expect(loadMore).toBeFocused();
    await expect(page.locator('p[aria-live="polite"]')).toHaveText('20 additional records loaded. 40 records total.');
    await page.keyboard.press('Enter');
    await expect(page.getByLabel('Operations results').getByRole('listitem')).toHaveCount(45);
    await expect(loadMore).toBeFocused();
    await expect(loadMore).toHaveAttribute('aria-disabled', 'true');
    await expect(page.locator('p[aria-live="polite"]')).toHaveText('5 additional records loaded. 45 records total. End of operations history.');
    await expect(page.getByText('End of operations history.', { exact: true })).toBeVisible();
    await page.getByRole('combobox', { name: 'Zone', exact: true }).selectOption({ label: 'Terrace' });
    await expect(page.getByLabel('Operations results')).toHaveCount(0);
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('This zone filter excludes legacy and unassigned records.')).toBeVisible();
    await expect(page.getByText('No history records for this period.')).toBeVisible();
    await page.getByRole('button', { name: 'Reset filters' }).click();
    await expect(page.getByLabel('Operations results')).toHaveCount(0);
    const other = addQueue('Second operations fixture', f.host.userId, cleanup);
    await page.reload();
    await page.getByRole('combobox', { name: 'Queue', exact: true }).selectOption(other);
    await expect(page).toHaveURL(new RegExp(`queueId=${other}`));
    await page.getByRole('button', { name: 'Apply filters' }).click();
    await expect(page.getByText('No history records for this period.')).toBeVisible();
  });
});
