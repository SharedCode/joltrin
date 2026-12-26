import { test, expect } from '@playwright/test';

/** The tool comparison has its own page. Old homepage links to its sections still find it. */

for (const id of ['compare', 'only-joltrin', 'limits', 'plain-words']) {
  test(`an old link to /#${id} lands on the compare page`, async ({ page }) => {
    await page.goto(`/#${id}`);
    await expect(page).toHaveURL(new RegExp(`/compare/#${id}$`));
    await expect(page.locator(`#${id}`)).toBeInViewport();
  });
}

for (const width of [320, 375, 768, 1440]) {
  test(`the table scrolls in its own box, not the page, at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 812 });
    await page.goto('/compare/');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Which tool checks that the backup happened?');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  });
}
