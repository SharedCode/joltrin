import { test, expect, Page } from '@playwright/test';

/**
 * The Arena has its own inquiry form. A bot check may ask a person to press again, but it must
 * always answer, and the answer must be where the person is looking: next to the button.
 */
const SEND = '**/api/billing/enterprise-contact';

const open = async (page: Page) => {
  await page.goto('/arena/', { waitUntil: 'load' });
  await page.getByRole('button', { name: /enterprise|deploy|talk to us|production/i }).locator('visible=true').first().click();
  const form = page.locator('form').filter({ has: page.locator('#arena-hp') });
  await form.locator('[name="name"]').fill('Test Person');
  await form.locator('[name="email"]').fill('test@example.test');
  await form.locator('[name="company"]').fill('Test Company');
  return form;
};

for (const [width, height] of [[375, 667], [1280, 800]] as const) {
  test.describe(`Arena inquiry form at ${width}px`, () => {
    test.use({ viewport: { width, height } });

    test('a person whose autofill filled the hidden field is told to press again, and then it sends', async ({ page }) => {
      const sent: any[] = [];
      await page.route(SEND, (route) => { sent.push(route.request().postDataJSON()); return route.fulfill({ json: { ticket: 'JT-TEST1' } }); });
      const form = await open(page);
      // React keeps its own copy of the value, so set it the way a browser's autofill does.
      await form.locator('#arena-hp').evaluate((el: HTMLInputElement) => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(el, 'https://example.test');
        el.dispatchEvent(new Event('input', { bubbles: true }));
      });
      const send = form.locator('button[type="submit"]');
      await send.click();
      await expect(form.getByRole('alert')).toHaveText('Not sent yet. Please press the button again.');
      await expect(form.getByRole('alert')).toBeInViewport({ ratio: 1 });
      await expect(send, 'the button it talks about is in view too').toBeInViewport({ ratio: 1 });
      expect(sent).toHaveLength(0);
      await send.click();
      await expect(page.getByText('JT-TEST1')).toBeVisible();
      expect(sent).toHaveLength(1);
      expect(sent[0].hp_check, 'the server drops a message with this set').toBe('');
    });

    test('a failed send is said next to the button, and the answers stay', async ({ page }) => {
      await page.route(SEND, (route) => route.fulfill({ status: 503, body: '{}' }));
      const form = await open(page);
      await page.waitForTimeout(1300);
      await form.locator('button[type="submit"]').click();
      await expect(form.getByText('No ticket was opened')).toBeInViewport({ ratio: 1 });
      await expect(form.locator('button[type="submit"]')).toBeInViewport({ ratio: 1 });
      await expect(form.locator('[name="name"]')).toHaveValue('Test Person');
    });
  });
}
