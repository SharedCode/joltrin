import { test, expect, type Page } from '@playwright/test';

/** A visitor sees what Pro is and what it costs before any form. The plans have their own page, and old links still find it. */

const price = '$9.99';

async function expectPlans(page: Page) {
  await expect(page).toHaveURL(/\/pricing\/#pro$/);
  const pro = page.locator('#pro');
  await expect(pro.getByRole('heading', { name: 'Pro' })).toBeInViewport();
  await expect(pro.getByText(price)).toBeInViewport();
  // The page moves the keyboard to the card as well.
  await expect.poll(() => page.evaluate(() => document.activeElement?.id)).toBe('pro');
  await expect(page.locator('#pro-checkout-modal')).toBeHidden();
}

for (const width of [320, 375, 768, 1440]) {
  test.describe(`${width}px`, () => {
    test.use({ viewport: { width, height: 812 } });

    for (const id of ['pro-price-btn', 'top-pro-btn']) {
      test(`#${id} on the homepage goes to the plans, not to a form`, async ({ page }) => {
        await page.goto('/');
        await page.locator(`#${id}`).click();
        await expectPlans(page);
      });
    }

    test('the page never scrolls sideways, and the three plans fit', async ({ page }) => {
      await page.goto('/pricing/');
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
      for (const card of await page.locator('#plans > div').all()) {
        const box = (await card.boundingBox())!;
        expect(box.x).toBeGreaterThanOrEqual(0);
        expect(box.x + box.width).toBeLessThanOrEqual(width);
      }
    });
  });
}

for (const [old, target] of [['pricing', 'pricing'], ['pro', 'pro'], ['faq', 'faq'], ['enterprise', 'enterprise'], ['why-pay', 'why-pay'], ['pro-onboarding', 'pro-onboarding'], ['pii-demo', 'pii-demo']]) {
  test(`an old link to /#${old} lands on the pricing page`, async ({ page }) => {
    await page.goto(`/#${old}`);
    await expect(page).toHaveURL(new RegExp(`/pricing/#${target}$`));
    await expect(page.locator(`#${target}`)).toBeInViewport();
  });
}

test('the homepage card gives the price and leads to the plans', async ({ page }) => {
  await page.goto('/');
  const card = page.locator('#joltrin-pro');
  await expect(card).toContainText('$9.99 /month per team');
  await expect(card).toContainText('Shared policies and team governance.');
  await card.getByRole('link', { name: 'Compare plans' }).click();
  await expect(page).toHaveURL(/\/pricing\/$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Start free. Add Pro for your team.');
});

test('the phone menu goes to the plans', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await page.locator('#mobile-menu-btn').click();
  await page.locator('#mobile-menu-panel').getByRole('link', { name: /Get Pro/ }).click();
  await expectPlans(page);
});

test('from the keyboard: banner, plans, form, Escape, and Back returns to the homepage', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await page.locator('#pro-price-btn').focus();
  await page.keyboard.press('Enter');
  await expectPlans(page);

  const request = page.locator('#pro').getByRole('button', { name: 'Request Pro' });
  await request.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#pro-team-name')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.locator('#pro-checkout-modal')).toBeHidden();
  await expect(request).toBeFocused();

  await page.goBack();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator('h1')).toBeInViewport();
});

test('the benefits and the steps come before any form', async ({ page }) => {
  await page.goto('/pricing/');
  const pricing = page.locator('#pricing');
  await expect(pricing.locator('#why-pay')).toContainText('Why pay when the core is free?');
  for (const said of ['$0', price, 'Custom']) await expect(page.locator('#plans')).toContainText(said);
  await expect(pricing.locator('#pro-onboarding li')).toHaveText([/^1\. Request Pro/, /^2\. Review it on Stripe/, /^3\. We set it up with you/]);
  const order = await page.evaluate(() => ['plans', 'pro-benefits', 'pro-onboarding', 'today', 'enterprise'].map((id) => document.getElementById(id)!.getBoundingClientRect().top));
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

for (const [button, tier] of [['Talk to us', 'enterprise'], ['Join the waitlist', 'hosted']]) {
  test(`"${button}" opens the contact form with the right choice picked`, async ({ page }) => {
    await page.goto('/pricing/');
    await page.getByRole('button', { name: button, exact: true }).click();
    await expect(page.locator('#inq-name')).toBeFocused();
    await expect(page.locator('#inq-tier')).toHaveValue(tier);
  });
}
