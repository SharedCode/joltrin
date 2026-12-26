import { test, expect } from '@playwright/test';

/** One page lists every demo. */

const names = ['Verification Barrier', 'Taint Barrier', 'Private Intent', 'TestGuard', 'Agent Arena', 'Storage Engine', 'B-tree game', 'Intro video'];

test('every demo has a card, and every card leads somewhere', async ({ page, request, baseURL }) => {
  await page.goto('/demos/');
  const cards = page.getByRole('navigation', { name: 'All demos' }).getByRole('link');
  await expect(cards.locator('.name')).toHaveText(names);
  for (const card of await cards.all()) {
    const url = new URL(await card.evaluate((a: HTMLAnchorElement) => a.href));
    expect((await request.get(url.pathname, { baseURL })).status(), url.href).toBe(200);
    if (!url.hash) continue;
    await page.goto(url.pathname + url.hash);
    await expect(page.locator(url.hash), url.href).toBeInViewport();
    await page.goto('/demos/');
  }
});

for (const width of [320, 375, 768, 1440]) {
  test(`the demos page never scrolls sideways at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 812 });
    await page.goto('/demos/');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  });
}

for (const id of ['verification-barrier', 'agent-team', 'k8s-gate']) {
  test(`an old homepage link to #${id} opens it on the demos page`, async ({ page }) => {
    await page.goto(`/#${id}`);
    await page.waitForURL(`**/demos/#${id}`);
    await expect(page.locator(`#${id}`)).toBeInViewport();
  });
}
