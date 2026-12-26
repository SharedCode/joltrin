import { test, expect } from '@playwright/test';

test.describe('A link to a page that does not exist', () => {
  test('stays on the page, says what happened and offers the homepage', async ({ page }) => {
    const res = await page.goto('/no-such-thing');
    expect(res!.status()).toBe(404);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('That page is not here.');
    await expect(page.locator('#path')).toHaveText('/no-such-thing');
    await expect(page.locator('#go')).toHaveAttribute('href', '/');
    expect(new URL(page.url()).pathname).toBe('/no-such-thing');
  });

  for (const [bad, good] of [
    ['/docs/agent-protocol/', '/docs/'],
    ['/doc/', '/docs/'],
    ['/docs/private-intnt/', '/docs/'],
    ['/api/reference', '/docs/'],
    ['/old/docs-for-agents', '/agents/'],
    ['/privateintent/', '/private-intent/'],
    ['/security', '/secure-agents/'],
    ['/agent/', '/agents/'],
    ['/joltrin/arena/old', '/arena/'],
    ['/pro', '/pricing/'],
    ['/protocol', '/'],
    ['/vs/opa', '/compare/'],
    ['/quickstart', '/#get-joltrin'],
  ]) {
    test(`${bad} offers ${good}`, async ({ page }) => {
      await page.goto(bad);
      await expect(page.locator('#go')).toHaveAttribute('href', good);
    });
  }

  test('every page it links to exists', async ({ page, request }) => {
    await page.goto('/no-such-thing');
    const hrefs = await page.locator('a[href^="/"]').evaluateAll(as => as.map(a => a.getAttribute('href')!));
    expect(hrefs.length).toBeGreaterThan(6);
    for (const href of [...hrefs, '/btree/', '/arena/', '/pilot/', '/engine/', '/about/', '/compare/']) {
      expect((await request.get(href)).status(), href).toBe(200);
    }
    await page.goto('/');
    for (const id of ['joltrin-pro', 'get-joltrin']) await expect(page.locator(`#${id}`), id).toHaveCount(1);
  });

  test('shows the address as text, whatever is in it', async ({ page }) => {
    await page.goto('/%3Cimg%20src=x%20onerror=window.hit=1%3E');
    await expect(page.locator('#path')).toHaveText('/<img src=x onerror=window.hit=1>');
    expect(await page.evaluate(() => (window as { hit?: number }).hit)).toBeUndefined();
  });

  test('shows an address that cannot be decoded as it came', async ({ page, request }) => {
    // The test server refuses such an address itself, so hand the page over directly.
    const body = await (await request.get('/404.html')).text();
    await page.route('**/docs/%E0%A4%A', route => route.fulfill({ status: 404, contentType: 'text/html', body }));
    await page.goto('/docs/%E0%A4%A');
    await expect(page.locator('#path')).toHaveText('/docs/%E0%A4%A');
    await expect(page.locator('#go')).toHaveAttribute('href', '/docs/');
  });

  test('a very long address does not push the page sideways on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto('/' + 'x'.repeat(600));
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
  });

  test('works without JavaScript', async ({ browser, baseURL }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false, baseURL });
    const page = await ctx.newPage();
    await page.goto('/no-such-thing');
    await expect(page.locator('#go')).toHaveAttribute('href', '/');
    await expect(page.getByRole('link', { name: 'Docs' })).toBeVisible();
    await ctx.close();
  });
});
