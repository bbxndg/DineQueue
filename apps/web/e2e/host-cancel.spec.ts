import { test, expect } from '@playwright/test';
import { withQueue, join, sql, headers } from './polling-fixture';

for (const mode of ['MANUAL', 'SEATING']) {
  test(`Host cancellation: ${mode} abandoned waiting ticket requires reason and remains in history`, async ({ browser }) => {
    await withQueue(browser, async (f, cleanup) => {
      cleanup.push(async () => sql(`DELETE FROM operation_events WHERE queue_id='${f.queue}';`));
      const ticket = await join(f.customer, f.queue);
      // A closed seating queue and an expired customer login must not prevent Host cleanup.
      if (mode === 'SEATING') sql(`UPDATE service_queues SET operations_mode='SEATING',is_active=false WHERE id='${f.queue}';
        UPDATE sessions SET created_at=now()-interval '2 hours',expires_at=now()-interval '1 minute' WHERE user_id='${f.customer.userId}';`);
      const page = f.host.page;
      await page.goto(`/host/queue?queue=${f.queue}`);
      await page.getByRole('button', { name: `Cancel ticket ${ticket.ticketCode}`, exact: true }).click();
      const dialog = page.getByRole('dialog', { name: `Cancel ticket ${ticket.ticketCode}?`, exact: true });
      await expect(dialog).toBeVisible();
      await expect(dialog.getByRole('button', { name: 'Confirm cancellation' })).toBeDisabled();
      await dialog.getByRole('button', { name: 'Keep ticket' }).click();
      await expect(page.getByTestId('waiting-row')).toHaveCount(1);
      await page.getByRole('button', { name: `Cancel ticket ${ticket.ticketCode}`, exact: true }).click();
      await dialog.getByLabel('Cancellation reason').selectOption('CUSTOMER_LEFT');
      await page.setViewportSize({ width: 360, height: 800 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await dialog.getByRole('button', { name: 'Confirm cancellation' }).click();
      await expect(page.getByTestId('waiting-row')).toHaveCount(0, { timeout: 15000 });
      await expect(page.getByRole('status').filter({ hasText: `Ticket ${ticket.ticketCode} cancelled.` })).toBeVisible();
      const again = await page.request.post(`/api/v1/host/queues/${f.queue}/entries/${ticket.id}/cancel`, { headers: headers(f.host), data: { reasonCode: 'CUSTOMER_LEFT' } });
      expect(again.status()).toBe(409);
      await page.getByRole('link', { name: 'Operations history', exact: true }).click();
      await page.getByRole('button', { name: 'Apply filters' }).click();
      await expect(page.getByText('Reason: Customer left the restaurant')).toBeVisible();
      if (mode === 'MANUAL') {
        await f.customer.page.goto('/my-queue/history');
        await expect(f.customer.page.getByTestId('history-code')).toContainText(ticket.ticketCode);
        await expect(f.customer.page.getByText('Cancelled', { exact: true })).toBeVisible();
      }
    });
  });
}

test('Host cancellation: a stalled request times out, refreshes and leaves the waiting ticket usable', async ({ browser }) => {
  await withQueue(browser, async f => {
    const ticket = await join(f.customer, f.queue);
    const page = f.host.page;
    await page.goto(`/host/queue?queue=${f.queue}`);
    let release!: () => void;
    const held = new Promise<void>(resolve => { release = resolve; });
    const pattern = `**/entries/${ticket.id}/cancel`;
    await page.route(pattern, async route => { await held; await route.abort().catch(() => undefined); });
    try {
      await page.getByRole('button', { name: `Cancel ticket ${ticket.ticketCode}`, exact: true }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByLabel('Cancellation reason').selectOption('CUSTOMER_REQUEST');
      await dialog.getByRole('button', { name: 'Confirm cancellation' }).click();
      await expect(page.getByRole('alert').filter({ hasText: 'The cancellation could not be confirmed.' })).toHaveText('The cancellation could not be confirmed. Close this dialog and review the refreshed queue before trying again.', { timeout: 15000 });
      await expect(page.getByTestId('waiting-row')).toHaveCount(1);
      await expect(dialog).toBeVisible();
      await expect(dialog.getByLabel('Cancellation reason')).toHaveValue('CUSTOMER_REQUEST');
      await expect(dialog.getByRole('button', { name: 'Confirm cancellation' })).toBeDisabled();
      await dialog.getByRole('button', { name: 'Close and review queue' }).click();
      await expect(page.getByRole('button', { name: `Cancel ticket ${ticket.ticketCode}`, exact: true })).toBeEnabled();
    } finally { release(); await page.unroute(pattern); }
  });
});

for (const committed of [false, true]) {
  test(`Host cancellation: ${committed ? 'lost committed response refreshes without resubmitting' : 'server rejection preserves reason for retry'}`, async ({ browser }) => {
    await withQueue(browser, async (f, cleanup) => {
      cleanup.push(async () => sql(`DELETE FROM operation_events WHERE queue_id='${f.queue}';`));
      const ticket = await join(f.customer, f.queue);
      const page = f.host.page;
      await page.goto(`/host/queue?queue=${f.queue}`);
      let writes = 0;
      const pattern = `**/entries/${ticket.id}/cancel`;
      await page.route(pattern, async route => {
        writes++;
        if (committed) { const response = await route.fetch(); expect(response.status()).toBe(200); await route.abort(); }
        else await route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: { code: 'INTERNAL_ERROR' } }) });
      });
      await page.getByRole('button', { name: `Cancel ticket ${ticket.ticketCode}`, exact: true }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByLabel('Cancellation reason').selectOption('CUSTOMER_LEFT');
      await dialog.getByRole('button', { name: 'Confirm cancellation' }).click();
      if (committed) {
        await expect(page.getByTestId('waiting-row')).toHaveCount(0);
        await expect(dialog).toHaveCount(0);
      } else {
        await expect(dialog.getByRole('alert')).toBeVisible();
        await expect(dialog.getByLabel('Cancellation reason')).toHaveValue('CUSTOMER_LEFT');
        await expect(dialog.getByRole('button', { name: 'Confirm cancellation' })).toBeEnabled();
        await expect(page.getByTestId('waiting-row')).toHaveCount(1);
      }
      expect(writes).toBe(1);
      await page.unroute(pattern);
      if (!committed) {
        await dialog.getByRole('button', { name: 'Confirm cancellation' }).click();
        await expect(page.getByTestId('waiting-row')).toHaveCount(0);
      }
    });
  });
}
