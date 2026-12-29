import { expect, test } from '@playwright/test';

test('the page after a Pro payment says what happens next, and every link on it works', async ({ page, request }) => {
  await page.goto('/thanks/');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Thanks for choosing Pro.');
  await expect(page.getByText('We email you at that address')).toBeVisible();
  await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'noindex');
  expect(await (await request.get('/sitemap.xml')).text()).not.toContain('/thanks/');
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(wide).toBeLessThanOrEqual(0);
  for (const href of await page.locator('a').evaluateAll((links) => links.map((a) => a.getAttribute('href') ?? ''))) {
    await page.goto(href);
    const { hash } = new URL(page.url());
    if (hash) await expect(page.locator(hash)).toBeAttached();
    await expect(page, href).not.toHaveTitle(/not found/i);
  }
});
