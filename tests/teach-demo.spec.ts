import { test, expect } from '@playwright/test';

/**
 * The demo on /demos/: five agent mistakes, each from attempt to correction.
 * What Joltrin says in it is checked against the real hook in
 * cmd/sop-mcp-server/site_demo_test.go. This covers how it behaves.
 */
const panels = ['dropdb', 'terraform', 'test', 'claim', 'off'];
const order = ['try', 'block', 'teach', 'fix', 'ok'];

test.describe('The demo of five agent mistakes', () => {
  test('every session goes from the attempt, through a block and a lesson, to the correction', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    for (const id of panels) {
      expect(await page.locator(`#gd-${id} .gd-line`).evaluateAll((l) => l.map((e) => (e as HTMLElement).dataset.k))).toEqual(order);
    }
  });

  test('plays by itself once it is in view, line by line, to the end', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    const lines = page.locator('#gd-dropdb .gd-line');
    await page.locator('.gd-stage').evaluate((e) => e.scrollIntoView({ block: 'center' }));
    await expect(lines.nth(0).locator('div')).toHaveCSS('opacity', '1');
    await expect(lines.nth(4).locator('div')).toHaveCSS('opacity', '0');
    await expect(lines.nth(4).locator('div')).toHaveCSS('opacity', '1', { timeout: 20_000 });
    await expect(page.locator('.gd-bar [data-play]')).toHaveText('Replay');
  });

  test('is never an empty panel: the attempt and every step name show before it plays, and after each pick', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    const check = async (id: string) => {
      const lines = page.locator(`#gd-${id} .gd-line`);
      // Read in one go, so a slow machine cannot let the replay move on in between.
      const seen = await lines.evaluateAll((els) => els.map((e) => [getComputedStyle(e).opacity, getComputedStyle(e.querySelector('b')!).visibility, e.classList.contains('in')]));
      expect(seen.map(([o, v]) => [o, v]), id).toEqual(Array(5).fill(['1', 'visible']));
      expect(seen[0][2], `${id} shows the attempt`).toBe(true);
    };
    await check('dropdb');
    for (const [i, id] of panels.entries()) {
      await page.locator('.gd-tabs').getByRole('tab').nth(i).click();
      await check(id);
    }
  });

  test('every session is over in under five seconds, and the box fits on a phone', async ({ page }) => {
    await page.clock.install();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/demos/', { waitUntil: 'load' });
    // Leave room for the browser's own bars, 106px.
    expect(await page.locator('.gd-box').evaluate((e) => e.offsetHeight)).toBeLessThan(844 - 106);
    for (const [i, id] of panels.entries()) {
      await page.locator('.gd-tabs').getByRole('tab').nth(i).click();
      await page.clock.runFor(5000);
      await expect(page.locator(`#gd-${id} .gd-line.in`), id).toHaveCount(5);
      await expect(page.locator('.gd-bar [data-play]')).toHaveText('Replay');
    }
  });

  test('says which step it is on, aloud only after the visitor pressed something', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    const where = page.locator('.gd-bar').getByRole('status');
    await expect(where).toHaveText('Step 1 of 5: Agent runs');
    await expect(where).toHaveAttribute('aria-live', 'off');
    await page.locator('.gd-tabs').getByRole('tab').nth(1).click();
    await expect(where).toHaveAttribute('aria-live', 'polite');
    await expect(where).toHaveText('Step 2 of 5: Joltrin blocks');
  });

  test('pause holds it, play goes on from there', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    await page.locator('.gd-stage').evaluate((e) => e.scrollIntoView({ block: 'center' }));
    const play = page.locator('.gd-bar [data-play]');
    const shown = page.locator('#gd-dropdb .gd-line.in');
    await expect(shown).not.toHaveCount(0);
    // The first line shows before it plays. A click that early starts the demo, it does not pause it.
    await expect(play).toHaveText('Pause');
    await play.click();
    await expect(play).toHaveText('Play');
    const held = await shown.count();
    await page.waitForTimeout(3500);
    await expect(shown).toHaveCount(held);
    await play.click();
    await expect.poll(() => shown.count()).toBeGreaterThan(held);
  });

  test('tabs work with the arrow keys and show one session at a time', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    const tabs = page.locator('.gd-tabs').getByRole('tab');
    await expect(tabs).toHaveCount(5);
    await tabs.first().focus();
    await page.keyboard.press('ArrowRight');
    await expect(tabs.nth(1)).toBeFocused();
    await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
    await expect(page.locator('#gd-terraform')).toBeVisible();
    await expect(page.locator('#gd-dropdb')).toBeHidden();
    await page.keyboard.press('End');
    await expect(page.locator('#gd-off')).toBeVisible();
    await page.keyboard.press('ArrowRight');
    await expect(tabs.first()).toBeFocused();
  });

  test('changing the session does not move the page under it', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto('/demos/', { waitUntil: 'load' });
    const height = () => page.locator('.gd-box').evaluate((e) => e.offsetHeight);
    const before = await height();
    for (let i = 0; i < 5; i++) {
      await page.locator('.gd-bar [data-next]').click();
      expect(await height()).toBe(before);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('reduced motion shows the whole session at once, with no play button', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto('/demos/', { waitUntil: 'load' });
    for (const line of await page.locator('#gd-dropdb .gd-line').all()) await expect(line).toHaveCSS('opacity', '1');
    for (const said of await page.locator('#gd-dropdb .gd-line div').all()) await expect(said).toHaveCSS('opacity', '1');
    await expect(page.locator('.gd-bar [data-play]')).toHaveCount(0);
    await page.locator('.gd-tabs').getByRole('tab').nth(2).click();
    await expect(page.locator('#gd-test .gd-line').last()).toHaveCSS('opacity', '1');
  });

  test('a link to one session opens it', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    await page.getByRole('navigation', { name: 'All demos' }).getByRole('link', { name: 'TestGuard' }).click();
    await expect(page.locator('#gd-test')).toBeInViewport();
    await expect(page.locator('#tab-gd-test')).toHaveAttribute('aria-selected', 'true');
    await page.goto('/#gd-claim');
    await expect(page).toHaveURL(/\/demos\/#gd-claim$/);
    await expect(page.locator('#gd-claim')).toBeVisible();
  });

  test('all five sessions can be read without JavaScript', async ({ browser }) => {
    const context = await browser.newContext({ javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
      for (const id of panels) await expect(page.locator(`#gd-${id} .gd-line`).last()).toBeVisible();
    } finally {
      await context.close();
    }
  });
});
