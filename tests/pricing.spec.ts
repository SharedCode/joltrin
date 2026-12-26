import { test, expect } from '@playwright/test';

/** The plans have their own page. It says what Pro is, what it costs and what is only planned. */

for (const width of [320, 375, 768, 1440]) {
  test(`the pricing page never scrolls sideways and the three plans fit at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 812 });
    await page.goto('/pricing/');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    await expect(page.locator('#plans > div')).toHaveCount(3);
    for (const card of await page.locator('#plans > div').all()) {
      const box = (await card.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
    }
  });
}

test('a link to the Pro plan shows its price and moves the keyboard to it', async ({ page }) => {
  await page.goto('/pricing/#pro');
  await expect(page.locator('#pro').getByRole('heading', { name: 'Pro' })).toBeInViewport();
  await expect(page.locator('#pro').getByText('$9.99')).toBeInViewport();
  await expect.poll(() => page.evaluate(() => document.activeElement?.id)).toBe('pro');
});

test('the plans come first, then the benefits, the steps and what is not built', async ({ page }) => {
  await page.goto('/pricing/');
  const pricing = page.locator('#pricing');
  for (const said of ['$0', '$9.99', 'Custom']) await expect(page.locator('#plans')).toContainText(said);
  await expect(pricing.locator('#why-pay')).toContainText('Why pay when the core is free?');
  await expect(pricing.locator('#pro-onboarding li')).toHaveText([/^1\. Request Pro/, /^2\. Review it on Stripe/, /^3\. We set it up with you/]);
  const order = await page.evaluate(() => ['plans', 'pro-benefits', 'pro-onboarding', 'today'].map((id) => document.getElementById(id)!.getBoundingClientRect().top));
  expect(order).toEqual([...order].sort((a, b) => a - b));
});

test('the table says what is planned and what is not built', async ({ page }) => {
  await page.goto('/pricing/');
  const row = (name: string) => page.locator('#today').getByRole('row').filter({ hasText: name });
  await expect(row('Private Intent for teams')).toContainText('Planned');
  await expect(row('Hosted Joltrin Cloud')).toContainText('Planned, not available yet');
  await expect(row('Compliance exports')).toContainText('Not built');
  await expect(page.locator('#today')).toContainText('not certified to any compliance standard');
});

test('an early tap on Request Pro, before the page has loaded, still opens the form', async ({ page }) => {
  await page.addInitScript(() => {
    const watch = new MutationObserver(() => {
      const button = document.querySelector<HTMLButtonElement>('#pro button');
      if (!button) return;
      watch.disconnect();
      button.click();
    });
    watch.observe(document, { childList: true, subtree: true });
  });
  await page.goto('/pricing/');
  await expect(page.locator('#pro-checkout-modal')).toBeVisible();
});

test('from the keyboard: Request Pro opens the form, Escape closes it and gives the focus back', async ({ page }) => {
  await page.goto('/pricing/#pro');
  const request = page.locator('#pro').getByRole('button', { name: 'Request Pro' });
  await request.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#pro-team-name')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.locator('#pro-checkout-modal')).toBeHidden();
  await expect(request).toBeFocused();
});

for (const [button, tier] of [['Talk to us', 'enterprise'], ['Join the waitlist', 'hosted']]) {
  test(`"${button}" opens the contact form with the right choice picked`, async ({ page }) => {
    await page.goto('/pricing/');
    await page.getByRole('button', { name: button, exact: true }).click();
    await expect(page.locator('#inq-name')).toBeFocused();
    await expect(page.locator('#inq-tier')).toHaveValue(tier);
  });
}

test('an old link to the contact form on the homepage lands on it', async ({ page }) => {
  await page.goto('/#enterprise');
  await expect(page).toHaveURL(/\/pricing\/#enterprise$/);
  await expect(page.locator('#enterprise')).toBeInViewport();
});

test('an old pricing bookmark opens the plans, and Back returns to the page before it', async ({ page }) => {
  await page.goto('/docs/');
  await page.goto('/#pricing');
  await expect(page).toHaveURL(/\/pricing\/#pricing$/);
  await expect(page.locator('#pro')).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/docs\/$/);
});

for (const from of ['/docs/', '/agents/']) {
  test(`${from} links straight to the pricing page`, async ({ page }) => {
    await page.goto(from);
    const targets = await page.locator('a[href]').evaluateAll((links) =>
      links.map((a) => new URL((a as HTMLAnchorElement).href)).filter((url) => url.origin === location.origin).map((url) => url.pathname + url.hash));
    expect(targets).toContain('/pricing/');
    expect(targets.filter((target) => target.startsWith('/#pric'))).toEqual([]);
  });
}
