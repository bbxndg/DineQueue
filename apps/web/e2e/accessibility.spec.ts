import { test, expect, type Page } from '@playwright/test';
import { withQueue, join, setReady, hostPost, sql, headers } from './polling-fixture';

// Sprint 3 Feat 7 / G03: main Customer, Host and public pages at 360 px and 1280 px.
// Checks every page for: no horizontal page overflow, an accessible name on every
// interactive control, keyboard Tab reaching every enabled control with a visible
// focus indicator, and status shown as text. Isolated test fixtures only.

const RESTAURANT = '30000000-0000-4000-8000-000000000001';

type Issue = string;

/** Static checks: names and overflow. Returns human-readable issues. */
async function staticAudit(page: Page): Promise<Issue[]> {
  return page.evaluate(() => {
    const issues: string[] = [];
    if (document.documentElement.scrollWidth > innerWidth + 1) issues.push(`horizontal overflow ${document.documentElement.scrollWidth}>${innerWidth}`);
    const controls = Array.from(document.querySelectorAll<HTMLElement>('summary,a[href],button,input:not([type=hidden]),select,textarea,[role=button],[tabindex]:not([tabindex="-1"])'));
    for (const el of controls) {
      const style = getComputedStyle(el);
      if (style.display === 'none' || style.visibility === 'hidden' || el.closest('[hidden],[aria-hidden="true"]')) continue;
      const labelled = (el as HTMLInputElement).labels?.length
        || el.getAttribute('aria-label')?.trim()
        || (el.getAttribute('aria-labelledby') && document.getElementById(el.getAttribute('aria-labelledby')!)?.textContent?.trim())
        || (el.tagName !== 'INPUT' && el.tagName !== 'SELECT' && el.tagName !== 'TEXTAREA' && el.textContent?.trim())
        || el.getAttribute('title')?.trim();
      if (!labelled) issues.push(`unnamed ${el.tagName.toLowerCase()} ${el.outerHTML.slice(0, 80)}`);
    }
    return issues;
  });
}

/** Keyboard: Tab through the page; every enabled visible control is reached and shows focus. */
async function keyboardAudit(page: Page): Promise<{ issues: Issue[]; stops: number }> {
  const expected = await page.evaluate(() => Array.from(document.querySelectorAll<HTMLElement>('summary,a[href],button:not([disabled]),input:not([type=hidden]):not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])'))
    .filter(el => { const closed = el.closest('details:not([open])'); if (closed && !closed.querySelector('summary')?.contains(el)) return false; const s = getComputedStyle(el); const r = el.getBoundingClientRect(); return s.display !== 'none' && s.visibility !== 'hidden' && r.width > 0 && r.height > 0 && !el.closest('[inert],[aria-hidden="true"]'); }).length);
  await page.evaluate(() => { (document.activeElement as HTMLElement | null)?.blur(); window.scrollTo(0, 0); });
  const seen = new Set<string>();
  const issues: Issue[] = [];
  let last = '';
  // Native date inputs have internal day/month/year Tab stops: consecutive stops on
  // the same element count once; a cycle back to an earlier control ends the walk.
  for (let i = 0; i < expected * 4 + 5; i++) {
    await page.keyboard.press('Tab');
    const info = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el || el === document.body) return null;
      const s = getComputedStyle(el);
      // Identity of the DOM node itself (two unlabelled-looking date inputs must not merge).
      const w = window as unknown as { __a11yNext?: number };
      if (!el.dataset.a11yKey) el.dataset.a11yKey = String((w.__a11yNext = (w.__a11yNext ?? 0) + 1));
      const key = el.dataset.a11yKey;
      const visible = (s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0) || s.boxShadow !== 'none';
      const r = el.getBoundingClientRect();
      return { key, visible, inView: r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth, desc: el.outerHTML.slice(0, 80) };
    });
    if (!info) continue;
    if (info.key === last) continue;
    if (seen.has(info.key)) break;
    last = info.key;
    seen.add(info.key);
    if (!info.visible) issues.push(`no visible focus: ${info.desc}`);
    if (!info.inView) issues.push(`focused control scrolled out of view: ${info.desc}`);
  }
  if (seen.size < expected) issues.push(`keyboard reached ${seen.size} of ${expected} controls`);
  return { issues, stops: seen.size };
}

const pages = (f: { queue: string }, ticketId: string, slug: string) => ({
  customer: ['/', '/join', '/my-queue', '/my-queue/history', `/my-queue/${ticketId}`],
  host: [`/host/queue?queue=${f.queue}`, `/host/floor?queueId=${f.queue}`, `/host/history?queueId=${f.queue}`, `/host/analytics?queueId=${f.queue}`, '/host/floor/setup', `/host/display?queueId=${f.queue}`],
  public: [`/public/now-serving/${slug}`],
});

for (const width of [360, 1280]) {
  test(`G03 keyboard, labels, focus and layout at ${width}px across main pages`, async ({ browser }) => {
    test.setTimeout(240_000);
    await withQueue(browser, async (f, cleanup) => {
      sql(`INSERT INTO restaurant_configuration_grants(restaurant_id,user_id) VALUES ('${RESTAURANT}','${f.host.userId}');`);
      cleanup.push(async () => sql(`BEGIN; DELETE FROM queue_display_audit WHERE queue_id='${f.queue}'; DELETE FROM queue_display_settings WHERE queue_id='${f.queue}'; COMMIT;`));
      const slug = `a11y-${f.queue.slice(0, 8)}`;
      expect((await f.host.page.request.put(`/api/v1/host/queues/${f.queue}/display-settings`, { headers: headers(f.host), data: { expectedVersion: 0, enabled: true, slug } })).status()).toBe(200);
      // One completed ticket (history) and one called ticket (current call, public code).
      const done = await join(f.customer, f.queue);
      await setReady(f.customer, done.id, true);
      await hostPost(f.host, f.queue, '/call-next');
      await hostPost(f.host, f.queue, `/entries/${done.id}/complete`);
      const active = await join(f.customer, f.queue);
      await setReady(f.customer, active.id, true);
      await hostPost(f.host, f.queue, '/call-next');

      const all = pages(f, done.id, slug);
      const report: string[] = [];
      const run = async (page: Page, path: string) => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(path);
        await page.waitForLoadState('networkidle').catch(() => undefined);
        const fixed = await staticAudit(page);
        const kb = await keyboardAudit(page);
        report.push(`${width}px ${path.replace(f.queue, '{queue}').replace(done.id, '{ticket}').replace(slug, '{slug}')}: ${kb.stops} tab stops, ${fixed.length + kb.issues.length} issues`);
        expect([...fixed, ...kb.issues], `${width}px ${path}`).toEqual([]);
      };
      for (const path of all.customer) await run(f.customer.page, path);
      for (const path of all.host) await run(f.host.page, path);
      const anon = await browser.newContext();
      cleanup.push(async () => { await anon.close(); });
      const pub = await anon.newPage();
      for (const path of all.public) await run(pub, path);

      // Status and state are text, not color only.
      await f.customer.page.goto('/my-queue');
      await expect(f.customer.page.getByTestId('ticket-status')).toHaveText('CALLED');
      await f.customer.page.goto('/my-queue/history');
      await expect(f.customer.page.getByTestId('history-status').first()).toHaveText('Completed');
      await pub.goto(`/public/now-serving/${slug}`);
      await expect(pub.getByTestId('called-code')).toHaveText([active.ticketCode], { timeout: 15_000 });
      console.log(report.join('\n'));
    });
  });
}
