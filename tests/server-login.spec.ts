import { test, expect } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const loginPage = readFileSync(join(process.cwd(), 'tools/httpserver/templates/login.html'), 'utf8');

// The login page of the self-hosted server, with the provider list the server would send.
test('a sign-in provider name shows as text and never runs as HTML', async ({ page }) => {
  const name = '<img src=x onerror="window.__ran = true">Okta';
  await page.route('**/login-under-test', (route) => route.fulfill({ contentType: 'text/html', body: loginPage }));
  await page.route('**/api/auth/providers', (route) => route.fulfill({
    json: { providers: [{ id: 'okta', type: 'okta', display_name: name, required_tier: 'enterprise', is_entitled: false }] },
  }));
  await page.goto('/login-under-test');

  const button = page.locator('.sso-btn');
  await expect(button).toContainText(`Sign in with ${name}`);
  await expect(button.locator('svg')).toBeVisible();
  await expect(button.locator('.badge-enterprise')).toHaveText('Enterprise');

  await button.click();
  const error = page.locator('#login-error');
  await expect(error).toContainText(`${name} SSO requires an Enterprise license.`);
  await expect(error.getByRole('link', { name: 'Open a ticket' })).toHaveAttribute('href', 'https://joltrinhq.com/pricing/#enterprise');
  await expect(page.locator('img')).toHaveCount(0);
  expect(await page.evaluate(() => (window as any).__ran)).toBeUndefined();
});
