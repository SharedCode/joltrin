import { test, expect, type Page } from '@playwright/test';

/** A visitor sees what Pro is and what it costs before any form. Only the button in the Pro card opens the form. */

const price = '$9.99';

async function expectPlans(page: Page) {
  await expect(page).toHaveURL(/#pro$/);
  const pro = page.locator('#pro');
  await expect(pro).toBeFocused();
  await expect(pro.getByRole('heading', { name: 'Pro' })).toBeInViewport();
  await expect(pro.getByText(price)).toBeInViewport();
  // The sticky header must not cover the top of the card.
  await expect.poll(async () => {
    const [card, header] = [await pro.boundingBox(), await page.locator('header').first().boundingBox()];
    return card!.y - (header!.y + header!.height);
  }).toBeGreaterThanOrEqual(0);
  await expect(page.locator('#pro-checkout-modal')).toBeHidden();
}

for (const width of [320, 375, 768, 1440]) {
  test.describe(`${width}px`, () => {
    test.use({ viewport: { width, height: 812 } });

    for (const id of ['pro-price-btn', 'top-pro-btn']) {
      test(`#${id} goes to the plans, not to the form`, async ({ page }) => {
        await page.goto('/');
        await page.locator(`#${id}`).click();
        await expectPlans(page);
      });
    }

    test('a direct link lands on the Pro card', async ({ page }) => {
      await page.goto('/#pro');
      await expect(page.locator('#pro').getByText(price)).toBeInViewport();
      await expect(page.locator('#pro-checkout-modal')).toBeHidden();
    });
  });
}

test('the phone menu goes to the plans and closes', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/');
  await page.locator('#mobile-menu-btn').click();
  await page.locator('#mobile-menu-panel').getByRole('link', { name: /Get Pro/ }).click();
  await expectPlans(page);
  await expect(page.locator('#mobile-menu-panel')).toBeHidden();
});

test('from the keyboard: banner, plans, form, Escape, and Back returns to the top', async ({ page }) => {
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
  await expect(page).not.toHaveURL(/#pro$/);
  await expect(page.locator('h1')).toBeInViewport();
});

test('the plans say why to pay, all three prices and how Pro starts', async ({ page }) => {
  await page.goto('/#pricing');
  const pricing = page.locator('#pricing');
  await expect(pricing.locator('#why-pay')).toContainText('Why pay when the core is free?');
  for (const said of ['$0', price, 'Contact us']) await expect(pricing).toContainText(said);
  await expect(pricing.locator('#pro-onboarding li')).toHaveText([/^1\. Request Pro/, /^2\. Review it on Stripe/, /^3\. We set it up with you/]);
});
