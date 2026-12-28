import { test, expect } from '@playwright/test';

/** Teaching Agents Pro: what is free, what Pro adds, and what is not ready yet. */

test('the demo goes from one mistake to a team that knows, and starts over', async ({ page }) => {
  await page.goto('/teaching-agents/');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('One agent makes a mistake. Your entire team learns from it.');
  const demo = page.locator('#demo');
  const steps = demo.locator('.ta-step');
  await expect(steps.filter({ visible: true })).toHaveCount(1);
  const next = demo.locator('.ta-bar button');
  for (const name of ['Next: agent 1 fixes it', 'Next: share the lesson', 'Next: start agent 2']) {
    await expect(next).toHaveText(name);
    await next.press('Enter');
  }
  await expect(steps.nth(3)).toContainText('Blocked again. Your data is safe');
  await expect(steps.nth(3)).toContainText('Allowed. The mistake was made once.');
  await expect(demo.getByRole('status')).toHaveText('Step 4 of 4');
  await demo.getByRole('button', { name: 'Start over' }).click();
  await expect(steps.filter({ visible: true })).toHaveCount(1);
});

test('the whole demo reads without JavaScript', async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false });
  try {
    const page = await context.newPage();
    await page.goto('/teaching-agents/');
    for (const step of await page.locator('.ta-step').all()) await expect(step).toBeVisible();
  } finally {
    await context.close();
  }
});

test('the page says teaching on one machine is free and the trial is only planned', async ({ page }) => {
  await page.goto('/teaching-agents/');
  const row = (name: string) => page.locator('#free-and-pro').getByRole('row').filter({ hasText: name });
  await expect(row('on one machine').getByRole('cell').first()).toHaveText('Included');
  await expect(row('across machines').getByRole('cell').last()).toHaveText('Early access');
  await expect(row('14-day free trial').getByRole('cell').last()).toHaveText('Planned');
  await expect(page.locator('main')).toContainText('Joltrin does not retrain the model');
});

test('the page says what stops a bad lesson, and what does not', async ({ page }) => {
  await page.goto('/teaching-agents/');
  await expect(page.locator('#bad-lessons')).toContainText('it cannot allow a blocked step');
  await expect(page.locator('#bad-lessons')).toContainText('not that the machine is honest');
});

test('a visitor sees the plan before the form, and the form knows what they asked for', async ({ page }) => {
  await page.goto('/teaching-agents/');
  await page.getByRole('link', { name: 'Request early access' }).click();
  await expect(page).toHaveURL(/\/pricing\/#teaching-pro$/);
  await expect(page.locator('#teaching-pro')).toBeInViewport();
  await expect(page.locator('#pro-checkout-modal')).toBeHidden();
  await page.locator('#teaching-pro').getByRole('button', { name: 'Request early access' }).click();
  await expect(page.locator('#inq-name')).toBeFocused();
  await expect(page.locator('#inq-tier')).toHaveValue('pro');
  await expect(page.locator('#inq-message')).toHaveValue('I would like early access to Teaching Agents Pro.');
});

for (const from of ['/', '/demos/', '/pricing/']) {
  test(`${from} links to Teaching Agents Pro`, async ({ page }) => {
    await page.goto(from);
    await page.locator('main a[href$="teaching-agents/"]').first().click();
    await expect(page).toHaveURL(/\/teaching-agents\/$/);
  });
}

for (const width of [320, 375, 768, 1440]) {
  test(`Teaching Agents Pro never scrolls sideways at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 812 });
    await page.goto('/teaching-agents/');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    // The Pro column is the point of the table, so it is on screen without scrolling.
    const pro = (await page.locator('#free-and-pro th').nth(2).boundingBox())!;
    expect(pro.x + pro.width).toBeLessThanOrEqual(width);
  });
}
