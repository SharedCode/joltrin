import { test, expect } from '@playwright/test';

// The pages that load /assets/site-fx.js. It adds layers and effects and never
// hides content. These tests hold that: it loads without errors, it adds nothing
// for visitors who ask for reduced motion, pointer effects stay off for touch,
// and the pointer effects do what they say.
const pages = ['/', '/compare/', '/teaching-agents/', '/demos/', '/pricing/', '/agents/', '/btree/', '/play/', '/about/', '/docs/', '/secure-agents/', '/pilot/', '/engine/', '/private-intent/'];

for (const path of pages) {
  test(`${path} loads the effects without console or page errors`, async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    page.on('console', (m) => {
      if (m.type() === 'error' && !/Failed to load resource|net::ERR/.test(m.text())) errors.push(m.text());
    });
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto(path, { waitUntil: 'load' });
    expect(await page.evaluate(() => (window as unknown as { __siteFx?: boolean }).__siteFx)).toBe(true);
    expect(errors).toEqual([]);
  });

  test(`${path} adds no effects for visitors who ask for reduced motion`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto(path, { waitUntil: 'load' });
    await expect(page.locator('.fx-ring, .fx-light, .fx-grid, .fx-spot')).toHaveCount(0);
    expect(await page.evaluate(() => (window as unknown as { __siteFx?: boolean }).__siteFx)).toBeUndefined();
  });
}

test('the install panel and the agent gate figure get a running border light', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('/', { waitUntil: 'load' });
  await expect(page.locator('[data-fx="beam"] > .fx-ring')).toHaveCount(1);
  await page.goto('/about/', { waitUntil: 'load' });
  await expect(page.locator('.jx-gate > .fx-ring')).toHaveCount(1);
});

test('an eyebrow label decodes back to its real text', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('/about/', { waitUntil: 'load' });
  await expect(page.locator('[data-fx="decrypt"]').first()).toHaveText('About the Founders', { timeout: 4000 });
});

test('a card glows where the pointer is and stops when it leaves', async ({ page, hasTouch }) => {
  test.skip(hasTouch, 'Pointer effects are for a mouse or trackpad.');
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('/about/', { waitUntil: 'load' });
  const card = page.locator('#work .folio-card a').first();
  await card.scrollIntoViewIfNeeded();
  const box = (await card.boundingBox())!;
  await page.mouse.move(box.x + 30, box.y + 20);
  await page.mouse.move(box.x + 40, box.y + 24);
  await expect(card).toHaveClass(/fx-spot/);
  await expect.poll(() => card.evaluate((e) => (e as HTMLElement).style.getPropertyValue('--fx-x'))).toMatch(/px$/);
  await expect(page.locator('html')).toHaveClass(/fx-on/);
  await page.mouse.move(2, 2);
  await expect.poll(() => card.evaluate((e) => (e as HTMLElement).style.getPropertyValue('--fx-x'))).toBe('');
});

test('touch visitors get no cursor light', async ({ page, hasTouch }) => {
  test.skip(!hasTouch, 'Only meaningful on a touch device.');
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('/about/', { waitUntil: 'load' });
  await expect(page.locator('.fx-light, .fx-grid, .fx-spot')).toHaveCount(0);
});

test('the effects add no horizontal scroll at 375px', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.setViewportSize({ width: 375, height: 800 });
  for (const path of ['/', '/about/', '/agents/']) {
    await page.goto(path, { waitUntil: 'load' });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});
