import { test, expect } from '@playwright/test';
import { waitForWasmReady } from './helpers/wasm-lifecycle';

// The storage engine page. It loads the 6 MB engine itself, so a failed download has to say so.
test('a transfer commits and a conflict rolls back in the real engine', async ({ page }) => {
  await page.goto('/engine/', { waitUntil: 'domcontentloaded' });
  await waitForWasmReady(page);
  const log = page.locator('#terminal-logs');
  await page.getByRole('button', { name: /execute atomic transfer/i }).click();
  await expect(log).toContainText(/commit/i);
  await page.getByRole('button', { name: /simulate conflict/i }).click();
  await expect(log).toContainText('[ACID Rollback]');
});

test('every tab opens its own panel', async ({ page }) => {
  await page.goto('/engine/', { waitUntil: 'domcontentloaded' });
  await waitForWasmReady(page);
  const ids = await page.locator('.tab-btn').evaluateAll((els) => els.map((el) => el.id.replace('btn-', '')));
  expect(ids.length).toBeGreaterThanOrEqual(4);
  for (const id of ids) {
    await page.locator(`#btn-${id}`).click();
    await expect(page.locator(`#${id}`)).toBeVisible();
    await expect(page.locator('.tab-content:visible')).toHaveCount(1);
  }
});

test('says what happened when the engine cannot load, and offers a retry', async ({ page }) => {
  await page.route('**/sop.wasm', (route) => route.abort());
  await page.goto('/engine/', { waitUntil: 'load' });
  await expect(page.locator('#wasm-loader-overlay')).toContainText('The engine did not load');
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
});

for (const width of [375, 1440]) {
  test(`nothing moves when the engine starts, at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 812 });
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => { release = resolve; });
    await page.route('**/sop.wasm', async (route) => { await gate; await route.continue(); });
    await page.goto('/engine/', { waitUntil: 'domcontentloaded' });
    const top = () => page.locator('#durable-memory').evaluate((el) => Math.round(el.getBoundingClientRect().top + scrollY));
    await page.evaluate(() => document.fonts.ready);
    const before = await top();
    release();
    await expect(page.locator('#ledger-accounts-container')).toContainText('acc:005', { timeout: 30_000 });
    expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1);
  });
}

test('says what the engine is and how to use it in Go, before the engine loads', async ({ page }) => {
  await page.route('**/sop.wasm', (route) => route.abort());
  await page.goto('/engine/');
  const section = page.locator('#use-in-go');
  await expect(section).toContainText('go get github.com/sharedcode/joltrin/v5/inmemory');
  for (const link of await section.getByRole('link').all()) {
    expect((await page.request.get((await link.getAttribute('href'))!)).status()).toBe(200);
  }
});

for (const id of ['under-the-hood', 'durable-memory', 'live-experiences']) {
  test(`an old homepage link to #${id} lands on the engine page`, async ({ page }) => {
    await page.goto(`/#${id}`);
    await expect(page).toHaveURL(new RegExp(`/engine/#${id}$`));
    await waitForWasmReady(page);
    await expect(page.locator(`#${id}`)).toBeInViewport();
  });
}

test.describe('on a phone', () => {
  test.use({ viewport: { width: 375, height: 812 } });
  test('labels stay inside their boxes and icons keep their size', async ({ page }) => {
    await page.goto('/engine/', { waitUntil: 'domcontentloaded' });
    await waitForWasmReady(page);
    const cells = page.locator('#tx-tab span.uppercase', { hasText: /^(Atomicity|Consistency|Isolation|Durability)$/ });
    await expect(cells).toHaveCount(4);
    for (const cell of await cells.all()) {
      expect(await cell.evaluate((el) => el.getBoundingClientRect().right <= el.parentElement!.getBoundingClientRect().right)).toBe(true);
    }
    const widths = await page.locator('.tab-btn svg').evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().width)));
    expect(widths).toEqual(widths.map(() => 16));
  });
});

test('the benchmark tab does not scroll sideways on a 320px phone', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 });
  await page.goto('/engine/');
  await page.locator('#btn-bench-tab').click();
  await expect(page.locator('#bench-ops-label')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
});
