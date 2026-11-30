import { test, expect } from '@playwright/test';
import { addQueue, addUser, AUTO, headers, join, setReady, sql, withQueue } from './polling-fixture';

test('S3 Q01/U01-U03: independent queues, ready rank, polling and scoped Host access', async ({ browser }) => {
  await withQueue(browser, async ({ customer, host, queue }, cleanup) => {
    const earlier = await addUser(browser, 'CUSTOMER', cleanup);
    const second = addQueue('Second counter', host.userId, cleanup);
    sql(`UPDATE service_queues SET ticket_prefix='B' WHERE id='${second}'`);
    const first = await join(earlier, queue);
    const own = await join(customer, queue);
    await setReady(earlier, first.id, true);
    await customer.page.goto(`/my-queue/${own.id}`);
    await expect(customer.page.getByText('Mark your party Ready to see your current queue position.')).toBeVisible();
    await customer.page.getByRole('button', { name: 'Mark ready', exact: true }).click();
    await expect(customer.page.getByRole('region', { name: 'Queue position' })).toContainText('Current ready queue position: 2', AUTO);
    await setReady(earlier, first.id, false);
    await expect(customer.page.getByRole('region', { name: 'Queue position' })).toContainText('Current ready queue position: 1', AUTO);
    const other = await join(customer, second);
    expect(other.ticketCode).toBe('B-001');
    await customer.page.goto('/my-queue');
    await expect(customer.page.getByText('Second counter', { exact: true })).toBeVisible();
    await expect(customer.page.getByRole('article')).toHaveCount(2);
    const denied = await addUser(browser, 'HOST', cleanup);
    expect((await denied.page.request.get(`/api/v1/host/queues/${second}/entries?status=WAITING`)).status()).toBe(403);
    sql(`UPDATE service_queues SET operations_mode='SEATING' WHERE id='${queue}'`);
    await customer.page.goto(`/my-queue/${own.id}`);
    await expect(customer.page.getByText('Your turn depends on which connected tables become available for your party.')).toBeVisible();
    await customer.page.request.post('/api/v1/auth/logout', { headers: headers(customer) });
    await customer.page.reload();
    await expect(customer.page).toHaveURL(/\/login/);
  });
});
