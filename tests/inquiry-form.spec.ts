import { test, expect, Page } from '@playwright/test';
import { waitForFormReady } from './helpers/wasm-lifecycle';

// The form is how a buyer reaches us, so a press must never end in silence.
const FORMS = [
  { path: '/pricing/', ts: 'interest-ts', hidden: '#interest-hp', button: '#inq-submit-btn', status: '#form-status-alert' },
  { path: '/agents/', ts: 'interest-ts-agents', hidden: '#interest-hp-agents', button: '#inq-submit-btn-agents', status: '#agents-form-status-alert' },
];

async function fill(page: Page, button: string) {
  const form = page.locator('form', { has: page.locator(button) });
  await form.locator('[name="name"]').fill('Test Person');
  await form.locator('[name="email"]').fill('test@example.test');
  await form.locator('[name="company"]').fill('Test Company');
}

for (const f of FORMS) {
  for (const reason of ['autofill filled the hidden field', 'it was sent at once'] as const) {
    test(`${f.path} says so and lets the next press through when ${reason}`, async ({ page }) => {
      const sent: Record<string, string>[] = [];
      await page.route(/\/api\/(billing\/enterprise-)?contact$/, (route) => {
        sent.push(route.request().postDataJSON());
        return route.fulfill({ status: 200, contentType: 'application/json', body: '{"ticket":"T-1"}' });
      });
      await page.goto(f.path, { waitUntil: 'domcontentloaded' });
      await waitForFormReady(page, f.ts);
      await fill(page, f.button);
      await page.evaluate(([hidden, ts, why]) => {
        if (why.startsWith('autofill')) (document.querySelector(hidden) as HTMLInputElement).value = 'https://example.test';
        else (document.getElementById(ts) as HTMLInputElement).value = String(Date.now() + 5000);
      }, [f.hidden, f.ts, reason]);
      await page.locator(f.button).click();
      await expect(page.locator(f.status)).toContainText('Not sent yet. Please press the button again.');
      await expect(page.locator(f.status)).toBeInViewport();
      expect(sent).toHaveLength(0);

      await page.locator(f.button).click();
      await expect(page.locator(f.status)).toContainText('has been received');
      expect(sent).toHaveLength(1);
      expect(sent[0].hp_check, 'the server drops a message with this set').toBe('');
    });
  }
}

for (const f of FORMS) {
  test(`${f.path} sends a website typed without https, also with its section closed`, async ({ page }) => {
    const sent: Record<string, string>[] = [];
    await page.route(/\/api\/(billing\/enterprise-)?contact$/, (route) => {
      sent.push(route.request().postDataJSON());
      return route.fulfill({ status: 200, contentType: 'application/json', body: '{"ticket":"T-1"}' });
    });
    await page.goto(f.path, { waitUntil: 'domcontentloaded' });
    await waitForFormReady(page, f.ts);
    await fill(page, f.button);
    const website = page.locator('form', { has: page.locator(f.button) }).locator('[name="website"]');
    // Autofill reaches a field in a closed section too, and the browser cannot
    // point at a mistake in there, so the press would do nothing.
    await website.evaluate((el: HTMLInputElement) => {
      el.value = 'example.test';
      const section = el.closest('details');
      if (section) section.open = false;
    });
    await page.locator(f.button).click();
    await expect(page.locator(f.status)).toContainText('has been received');
    expect(sent[0].website).toBe('example.test');
  });
}

test('the button stays under a press while the form is still appearing', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('/pricing/', { waitUntil: 'load' });
  const top = () => page.locator('#inq-submit-btn').evaluate((el) => el.getBoundingClientRect().top);
  await page.evaluate(() => document.getElementById('inq-submit-btn')!.scrollIntoView({ block: 'center', behavior: 'instant' as ScrollBehavior }));
  const seen = [];
  for (let i = 0; i < 10; i++) { seen.push(await top()); await page.waitForTimeout(100); }
  expect(Math.max(...seen) - Math.min(...seen), JSON.stringify(seen)).toBeLessThanOrEqual(1);
});
